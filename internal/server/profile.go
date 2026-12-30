package server

import (
	"log"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxNameRunes = 20

// checkDisplayName returns why name, already trimmed, cannot be used as a
// display name, or "" if it can.
func checkDisplayName(name string) string {
	unusable := func(r rune) bool {
		// Other_Default_Ignorable は印字可能扱いでも画面に出ない文字(U+3164 など)
		return !unicode.IsPrint(r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
	}
	switch n := utf8.RuneCountInString(name); {
	// 不正な UTF-8 は U+FFFD(印字可能)として読まれるので、別に確かめる
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unusable):
		return "表示名に使えない文字が含まれています。"
	// 他人の固有IDを装えないようにする
	case strings.ContainsAny(name, "#＃"):
		return "表示名に「#」は使えません。"
	case n < 1 || n > maxNameRunes:
		return "表示名は1〜20文字で入力してください。"
	}
	return ""
}

type namePage struct {
	Name  string // 入力欄に入れる値
	Error string
}

func (s *server) nameForm(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "name", namePage{Name: u.DisplayName})
}

func (s *server) updateName(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if msg := checkDisplayName(name); msg != "" {
		s.render(w, r, http.StatusBadRequest, "name", namePage{Name: name, Error: msg})
		return
	}
	if err := s.Sessions.UpdateDisplayName(r.Context(), u.ID, name); err != nil {
		log.Printf("update display name: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/settings/name", http.StatusSeeOther)
}
