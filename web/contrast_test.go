package web

import (
	"io/fs"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// cssRule は宣言ブロック1つ。@media などの入れ子は、内側のブロックだけを拾う。
type cssRule struct {
	selectors []string
	decls     [][2]string // プロパティ名, 値
}

func readCSS(t *testing.T) string {
	t.Helper()
	b, err := FS.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(b), "")
}

func cssRules(t *testing.T) []cssRule {
	t.Helper()
	var rules []cssRule
	for _, m := range regexp.MustCompile(`([^{};]+)\{([^{}]*)\}`).FindAllStringSubmatch(readCSS(t), -1) {
		var r cssRule
		for _, s := range strings.Split(m[1], ",") {
			r.selectors = append(r.selectors, strings.TrimSpace(s))
		}
		for _, d := range strings.Split(m[2], ";") {
			if k, v, ok := strings.Cut(d, ":"); ok {
				r.decls = append(r.decls, [2]string{strings.TrimSpace(k), strings.TrimSpace(v)})
			}
		}
		rules = append(rules, r)
	}
	return rules
}

func (r cssRule) isRoot() bool { return len(r.selectors) == 1 && r.selectors[0] == ":root" }

// declsFor は selector を含む全ルールの宣言をまとめる（後の宣言が勝つ）。
func declsFor(rules []cssRule, selector string) map[string]string {
	m := map[string]string{}
	for _, r := range rules {
		for _, s := range r.selectors {
			if s == selector {
				for _, d := range r.decls {
					m[d[0]] = d[1]
				}
			}
		}
	}
	return m
}

func rootVars(t *testing.T) map[string]string {
	t.Helper()
	return declsFor(cssRules(t), ":root")
}

// luminance は WCAG 2.x の相対輝度。#rgb と #rrggbb を受け付ける。
func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	h, ok := strings.CutPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if !ok || len(h) != 6 || err != nil {
		t.Fatalf("%q is not a #rgb / #rrggbb color", hex)
	}
	lin := func(c uint64) float64 {
		v := float64(c&0xff) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(n>>16) + 0.7152*lin(n>>8) + 0.0722*lin(n)
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	x, y := luminance(t, a), luminance(t, b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

func TestContrastFunction(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want float64
	}{
		{"#fff", "#000", 21},
		{"#FFFFFF", "#FFFFFF", 1},
		{"#FFFFFF", "#8B5CF6", 4.23},
	} {
		if got := contrast(t, tt.a, tt.b); math.Abs(got-tt.want) > 0.01 {
			t.Errorf("contrast(%s, %s) = %.2f, want %.2f", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestPaletteVariables(t *testing.T) {
	vars := rootVars(t)
	for name, want := range map[string]string{
		"--bg": "#0F0B21", "--card": "#1A1436", "--line": "#6B5FA8", "--fg": "#E2E8F0",
		"--muted": "#A9A3C2", "--link": "#A78BFA", "--accent": "#8B5CF6",
		"--button-from": "#7C3AED", "--button-to": "#DB2777", "--button-fg": "#FFFFFF",
		"--time": "#00F59B", "--danger": "#FCA5A5",
	} {
		if got := vars[name]; !strings.EqualFold(got, want) {
			t.Errorf("%s = %q, want %s", name, got, want)
		}
	}
}

func TestContrast(t *testing.T) {
	vars := rootVars(t)
	check := func(fg, bg string, min float64) {
		t.Helper()
		if vars[fg] == "" || vars[bg] == "" {
			t.Errorf("%s / %s: not defined in :root", fg, bg)
			return
		}
		if got := contrast(t, vars[fg], vars[bg]); got < min {
			t.Errorf("%s (%s) / %s (%s) = %.2f, want >= %.1f", fg, vars[fg], bg, vars[bg], got, min)
		}
	}
	for _, bg := range []string{"--bg", "--card"} {
		for _, fg := range []string{"--fg", "--muted", "--link", "--time", "--danger"} {
			check(fg, bg, 4.5)
		}
		check("--line", bg, 3)
	}
	// グラデーションは両端を見る
	check("--button-fg", "--button-from", 4.5)
	check("--button-fg", "--button-to", 4.5)
}

// 変数の比が足りていても、使う側が別の色を指していれば意味が無いので、宣言も見る。
func TestColorUsage(t *testing.T) {
	rules := cssRules(t)
	button, body := declsFor(rules, ".button"), declsFor(rules, "body")

	for _, tt := range []struct{ selector, want string }{
		{".button", "var(--button-fg)"},
		{"a", "var(--link)"},
		{"body", "var(--fg)"},
		{".error", "var(--danger)"},
	} {
		if got := declsFor(rules, tt.selector)["color"]; got != tt.want {
			t.Errorf("%s color = %q, want %s", tt.selector, got, tt.want)
		}
	}

	bg := button["background"] + " " + button["background-image"]
	if !strings.Contains(bg, "var(--button-from)") || !strings.Contains(bg, "var(--button-to)") ||
		strings.Contains(bg, "--accent") {
		t.Errorf(".button background = %q, want --button-from and --button-to, not --accent", bg)
	}
	if body["background"] != "var(--bg)" && body["background-color"] != "var(--bg)" {
		t.Errorf("body background = %q, background-color = %q, want var(--bg)",
			body["background"], body["background-color"])
	}
}

func TestPlaceholderColor(t *testing.T) {
	for _, r := range cssRules(t) {
		for _, s := range r.selectors {
			if !strings.HasSuffix(s, "::placeholder") {
				continue
			}
			for _, d := range r.decls {
				if d[0] == "color" && d[1] == "var(--muted)" {
					return
				}
			}
		}
	}
	t.Error("::placeholder must use color:var(--muted)")
}

// isPlayerBackground は、直接 #000 を書いてよいプレーヤーの黒い下地かを返す。
func isPlayerBackground(r cssRule, property string) bool {
	for _, s := range r.selectors {
		if s != ".player-box" && s != "#player-wrap" {
			return false
		}
	}
	return property == "background" || property == "background-color"
}

func TestColorsOnlyInRoot(t *testing.T) {
	color := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch)\(`)
	roots := 0
	for _, r := range cssRules(t) {
		if r.isRoot() {
			roots++
			continue
		}
		for _, d := range r.decls {
			for _, c := range color.FindAllString(d[1], -1) {
				if (c != "#000" && c != "#000000") || !isPlayerBackground(r, d[0]) {
					t.Errorf("%s { %s: %s }: color %q outside :root", strings.Join(r.selectors, ","), d[0], d[1], c)
				}
			}
		}
	}
	if roots != 1 {
		t.Errorf(":root blocks = %d, want 1", roots)
	}
}

func TestNoColorsInMarkupOrScripts(t *testing.T) {
	// インライン SVG の fill="#..." や、JS から直接塗る色を拾う
	color := regexp.MustCompile(`(?i)(fill|stroke|stop-color|color|background)\s*[:=]\s*["']?(#[0-9a-f]{3,8}\b|rgba?\(|hsla?\()|\sstyle="`)
	// Svelte と TypeScript のソースは埋め込まれないので、ディレクトリから読む
	for _, fsys := range []fs.FS{FS, os.DirFS("src")} {
		err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(path, ".css") {
				return err
			}
			b, err := fs.ReadFile(fsys, path)
			if err != nil {
				return err
			}
			if m := color.Find(b); m != nil {
				t.Errorf("%s: %q (colors belong in style.css :root, no style attributes)", path, m)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// 部品の <style> に色や配置を書くと、style.css のテストが見落とす。
func TestNoStyleBlocksInComponents(t *testing.T) {
	names, err := fs.Glob(os.DirFS("src"), "*.svelte")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("no .svelte files in web/src")
	}
	style := regexp.MustCompile(`(?m)^\s*<style[\s>]`)
	for _, name := range names {
		b, err := os.ReadFile("src/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if style.Match(b) {
			t.Errorf("%s has a <style> block; put the rules in static/style.css", name)
		}
	}
}

func TestDarkOnly(t *testing.T) {
	if got := rootVars(t)["color-scheme"]; got != "dark" {
		t.Errorf("color-scheme = %q, want dark", got)
	}
	if strings.Contains(readCSS(t), "prefers-color-scheme") {
		t.Error("the palette must not switch with prefers-color-scheme")
	}
}

func TestHiddenAttributeWins(t *testing.T) {
	got := declsFor(cssRules(t), "[hidden]")["display"]
	if strings.ReplaceAll(got, " ", "") != "none!important" {
		t.Errorf("[hidden] display = %q, want none!important", got)
	}
}

func TestFocusVisible(t *testing.T) {
	visible := false
	for _, r := range cssRules(t) {
		selectors := strings.Join(r.selectors, ",")
		if !strings.Contains(selectors, ":focus-visible") {
			continue
		}
		for _, d := range r.decls {
			if d[0] != "outline" {
				continue
			}
			// 枠を input ではなくつまみに付けるとき、input 側は none になるので、none 自体は許す
			if f := strings.Fields(d[1]); len(f) > 0 && f[0] != "none" && f[0] != "0" && f[0] != "0px" {
				visible = true
			}
		}
	}
	if !visible {
		t.Error("style.css has no :focus-visible rule with a visible outline")
	}
}

// ヘッダーなどを画面に固定すると、スクロールでプレーヤーに重なる（YouTube の規約違反）。
func TestNothingPinnedToViewport(t *testing.T) {
	for _, r := range cssRules(t) {
		for _, d := range r.decls {
			if d[0] == "position" && (strings.Contains(d[1], "sticky") || strings.Contains(d[1], "fixed")) {
				t.Errorf("%s uses position:%s", strings.Join(r.selectors, ","), d[1])
			}
		}
	}
}

// 幅 360px で 200px 以上の高さを保ちつつ、横にはみ出さない。
func TestPlayerBoxSize(t *testing.T) {
	rules := cssRules(t)
	for _, sel := range []string{".player-box", "#player-wrap"} {
		d := declsFor(rules, sel)
		if d["width"] != "100%" || d["min-height"] != "200px" || strings.ReplaceAll(d["aspect-ratio"], " ", "") != "16/9" {
			t.Errorf("%s: width=%q min-height=%q aspect-ratio=%q, want 100%% / 200px / 16/9",
				sel, d["width"], d["min-height"], d["aspect-ratio"])
		}
		if d["border-radius"] != "" {
			t.Errorf("%s: border-radius clips the player", sel)
		}
	}
}
