package server

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// 秒 / 分:秒 / 時:分:秒。受け付ける形は web/src/time.ts とそろえる。
// 「:」の後を2桁に限るのは画面で打つ途中の 1:5 を読まないため、
// 先頭を5桁までにするのは DB の列(32ビット整数)に入らない値を通さないため。
var timestampForm = regexp.MustCompile(`^[0-9]{1,5}(:[0-5][0-9]){0,2}$`)

// parseTimestamp は「1:21:32」などを秒にする。全角の数字とコロンは半角と同じに読む。
func parseTimestamp(s string) (int, bool) {
	s = strings.Map(func(r rune) rune {
		if r >= '０' && r <= '：' {
			return r - 0xfee0
		}
		return r
	}, strings.TrimSpace(s))
	if !timestampForm.MatchString(s) {
		return 0, false
	}
	sec := 0
	for _, part := range strings.Split(s, ":") {
		n, _ := strconv.Atoi(part) // 形を確かめたので失敗しない
		sec = sec*60 + n
	}
	return sec, true
}

// formatTimestamp は 80 を "1:20"、3723 を "1:02:03" にする。
func formatTimestamp(sec int) string {
	if h := sec / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
