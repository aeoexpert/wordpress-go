package main

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const sessionCookie = "wpg_session"
const csrfCookie = "wpg_csrf"

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,39}$`)

func passwordDigest(password, salt string) string {
	digest, err := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(digest)
}

func validPassword(password string) bool { return len(password) >= 12 && len(password) <= 256 }

func equalSecret(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (a *app) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: a.secureCookie, SameSite: http.SameSiteLaxMode})
}

func (a *app) csrfCookie(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(csrfCookie)
	if err == nil && len(c.Value) == 64 {
		return c.Value
	}
	token := randomToken()
	a.cookie(w, csrfCookie, token, 0)
	return token
}

func checkForm(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie(csrfCookie)
	if err != nil || len(c.Value) != 64 || !equalSecret(c.Value, r.FormValue("csrf")) {
		http.Error(w, "The form session expired. Reload the page and try again.", http.StatusForbidden)
		return false
	}
	return true
}

func (a *app) currentUser(r *http.Request, d database) (account, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != 64 {
		return account{}, false
	}
	s, found := d.Sessions[tokenHash(c.Value)]
	if !found || !s.Expires.After(time.Now()) {
		return account{}, false
	}
	return d.user(s.User)
}

func (a *app) require(handler func(http.ResponseWriter, *http.Request, account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.currentUser(r, a.store.read())
		if !ok {
			if len(a.store.read().Users) == 0 {
				redirect(w, r, "/setup")
			} else {
				redirect(w, r, "/login")
			}
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			if err := r.ParseMultipartForm(2 << 20); err != nil {
				http.Error(w, "Could not read the upload (20 MB request limit).", http.StatusBadRequest)
				return
			}
			defer r.MultipartForm.RemoveAll()
		}
		if r.Method == http.MethodPost && !checkForm(w, r) {
			return
		}
		handler(w, r, u)
	}
}

func (a *app) startSession(w http.ResponseWriter, r *http.Request, id int, password string) error {
	const duration = 7 * 24 * time.Hour
	token := randomToken()
	now := time.Now()
	if err := a.store.update(func(d *database) error {
		user, found := d.user(id)
		if !found || !equalSecret(user.Password, password) {
			return formError("Your credentials changed. Sign in again.")
		}
		if old, err := r.Cookie(sessionCookie); err == nil {
			delete(d.Sessions, tokenHash(old.Value))
		}
		for key, s := range d.Sessions {
			if !s.Expires.After(now) {
				delete(d.Sessions, key)
			}
		}
		d.Sessions[tokenHash(token)] = session{User: id, Expires: now.Add(duration)}
		return nil
	}); err != nil {
		return err
	}
	a.cookie(w, sessionCookie, token, int(duration.Seconds()))
	a.cookie(w, csrfCookie, randomToken(), 0)
	return nil
}

func (a *app) setup(w http.ResponseWriter, r *http.Request) {
	if len(a.store.read().Users) > 0 {
		redirect(w, r, "/admin")
		return
	}
	v := view{Page: "setup", Title: "Set up your site", NeedSetupKey: a.setupKey != ""}
	if r.Method == http.MethodGet {
		a.render(w, r, http.StatusOK, v)
		return
	}
	if !checkForm(w, r) {
		return
	}
	if a.setupKey != "" && !equalSecret(a.setupKey, r.FormValue("setup_key")) {
		a.report(w, r, v, formError("The setup key is incorrect."))
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	tagline := strings.TrimSpace(r.FormValue("tagline"))
	username := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	password := r.FormValue("password")
	if title == "" || len(title) > 120 || len(tagline) > 300 || !usernamePattern.MatchString(username) || !validPassword(password) {
		a.report(w, r, v, formError("Enter a site name, a valid username, and a password of 12 to 256 characters."))
		return
	}
	salt := randomToken()
	digest := passwordDigest(password, salt)
	var id int
	err := a.store.update(func(d *database) error {
		if len(d.Users) > 0 {
			return formError("The site has already been configured.")
		}
		id = d.id()
		d.Settings = siteSettings{Title: title, Tagline: tagline, Theme: "linen", Comments: true}
		d.Users = append(d.Users, account{ID: id, Username: username, Name: username, Role: "admin", Password: digest, Salt: salt})
		return nil
	})
	if err == nil {
		err = a.startSession(w, r, id, digest)
	}
	if err != nil {
		a.report(w, r, v, err)
		return
	}
	redirect(w, r, "/admin")
}

var loginSlots = make(chan struct{}, 4)

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	v := view{Page: "login", Title: "Sign in"}
	d := a.store.read()
	if len(d.Users) == 0 {
		redirect(w, r, "/setup")
		return
	}
	if _, ok := a.currentUser(r, d); ok {
		redirect(w, r, "/admin")
		return
	}
	if r.Method == http.MethodGet {
		a.render(w, r, http.StatusOK, v)
		return
	}
	if !checkForm(w, r) {
		return
	}
	password := r.FormValue("password")
	username := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	select {
	case loginSlots <- struct{}{}:
		defer func() { <-loginSlots }()
	default:
		http.Error(w, "Too many sign-in attempts. Try again shortly.", http.StatusTooManyRequests)
		return
	}
	var user account
	for _, candidate := range d.Users {
		if candidate.Username == username {
			user = candidate
			break
		}
	}
	if !validPassword(password) || !equalSecret(passwordDigest(password, user.Salt), user.Password) {
		a.report(w, r, v, formError("The username or password is incorrect."))
		return
	}
	if err := a.startSession(w, r, user.ID, user.Password); err != nil {
		a.report(w, r, v, err)
		return
	}
	redirect(w, r, "/admin")
}

func (a *app) logout(w http.ResponseWriter, r *http.Request, u account) {
	c, _ := r.Cookie(sessionCookie)
	if err := a.store.update(func(d *database) error {
		delete(d.Sessions, tokenHash(c.Value))
		return nil
	}); err != nil {
		a.report(w, r, view{}, err)
		return
	}
	a.cookie(w, sessionCookie, "", -1)
	a.cookie(w, csrfCookie, "", -1)
	redirect(w, r, "/login")
}

var errMissing = errors.New("record not found")
