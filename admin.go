package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

func (a *app) dashboard(w http.ResponseWriter, r *http.Request, u account) {
	v := view{Page: "admin-dashboard", Title: "Dashboard", Section: "dashboard", User: u}
	d := a.store.read()
	for _, e := range d.Entries {
		if !canEdit(u, e) || e.Status == "trash" {
			continue
		}
		if e.Kind == "post" {
			v.PostCount++
		} else {
			v.PageCount++
		}
		v.Entries = append(v.Entries, e)
	}
	v.MediaCount = len(d.Media)
	for _, c := range d.Comments {
		if c.Status == "pending" {
			v.PendingCount++
		}
	}
	sort.Slice(v.Entries, func(i, j int) bool { return v.Entries[i].Updated.After(v.Entries[j].Updated) })
	v.Entries = v.Entries[:min(6, len(v.Entries))]
	a.render(w, r, http.StatusOK, v)
}

func (a *app) settings(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role != "admin" {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-settings", Title: "Settings", Section: "settings", User: u}
	d := a.store.read()
	for _, e := range d.Entries {
		if e.Kind == "page" && e.Public(time.Now()) {
			v.Entries = append(v.Entries, e)
		}
	}
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("saved") == "1" {
			v.Notice = "Settings saved."
		}
		a.render(w, r, http.StatusOK, v)
		return
	}
	next := siteSettings{
		Title: strings.TrimSpace(r.FormValue("title")), Tagline: strings.TrimSpace(r.FormValue("tagline")),
		URL: strings.TrimRight(strings.TrimSpace(r.FormValue("url")), "/"), Theme: r.FormValue("theme"),
		Home: positiveID(r.FormValue("home")), Comments: r.FormValue("comments") == "1",
	}
	if next.Title == "" || len(next.Title) > 120 || len(next.Tagline) > 300 ||
		!slices.Contains([]string{"linen", "ink", "garden"}, next.Theme) {
		a.report(w, r, v, formError("Enter a site title and select an available theme."))
		return
	}
	if next.URL != "" {
		address, err := url.Parse(next.URL)
		if err != nil || !slices.Contains([]string{"http", "https"}, address.Scheme) || address.Hostname() == "" ||
			address.User != nil || address.Path != "" || address.RawQuery != "" || address.Fragment != "" {
			a.report(w, r, v, formError("Enter a full site URL without a path, query, or fragment."))
			return
		}
	}
	err := a.store.update(func(d *database) error {
		if next.Home != 0 {
			e, ok := d.entry(next.Home)
			if !ok || e.Kind != "page" || !e.Public(time.Now()) {
				return formError("Select a published page as your home page.")
			}
		}
		d.Settings = next
		return nil
	})
	if err != nil {
		a.report(w, r, v, err)
		return
	}
	redirect(w, r, "/admin/settings?saved=1")
}

func (a *app) addComment(w http.ResponseWriter, r *http.Request) {
	if !checkForm(w, r) {
		return
	}
	kind := strings.Split(r.URL.Path, "/")[1]
	e, ok := publicBySlug(a.store.read(), kind, r.PathValue("slug"))
	if !ok {
		a.missing(w, r)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	body := strings.TrimSpace(r.FormValue("body"))
	if name == "" || len(name) > 100 || body == "" || len(body) > 5000 {
		v := view{Page: "reader", Title: e.Title, Entry: e}
		a.report(w, r, v, formError("Enter your name and a comment of up to 5,000 characters."))
		return
	}
	err := a.store.update(func(d *database) error {
		current, found := d.entry(e.ID)
		if !found || !current.Public(time.Now()) || !current.Comments || !d.Settings.Comments {
			return errMissing
		}
		d.Comments = append(d.Comments, comment{ID: d.id(), Entry: e.ID, Name: name, Body: body, Status: "pending", Created: time.Now().UTC()})
		return nil
	})
	if errors.Is(err, errMissing) {
		a.missing(w, r)
	} else if err != nil {
		a.report(w, r, view{}, err)
	} else {
		redirect(w, r, e.URL()+"?comment=pending#comments")
	}
}

func (a *app) moderate(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role == "author" {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-comments", Title: "Comments", Section: "comments", User: u}
	d := a.store.read()
	v.Comments = slices.Clone(d.Comments)
	slices.Reverse(v.Comments)
	if r.Method == http.MethodGet {
		a.render(w, r, http.StatusOK, v)
		return
	}
	id := positiveID(r.FormValue("id"))
	action := r.FormValue("action")
	err := a.store.update(func(d *database) error {
		index := slices.IndexFunc(d.Comments, func(c comment) bool { return c.ID == id })
		if index < 0 {
			return errMissing
		}
		switch action {
		case "approved", "pending", "spam":
			d.Comments[index].Status = action
		case "delete":
			d.Comments = slices.Delete(d.Comments, index, index+1)
		default:
			return formError("Choose a moderation action.")
		}
		return nil
	})
	if errors.Is(err, errMissing) {
		a.missing(w, r)
	} else if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, "/admin/comments")
	}
}

var imageTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp",
}

func (a *app) mediaLibrary(w http.ResponseWriter, r *http.Request, u account) {
	v := view{Page: "admin-media", Title: "Media library", Section: "media", User: u}
	v.Media = slices.Clone(a.store.read().Media)
	slices.Reverse(v.Media)
	if r.Method == http.MethodGet {
		a.render(w, r, http.StatusOK, v)
		return
	}
	if r.FormValue("action") == "delete" {
		if u.Role == "author" {
			a.missing(w, r)
			return
		}
		var deleted media
		err := a.store.update(func(d *database) error {
			index := slices.IndexFunc(d.Media, func(m media) bool { return m.ID == positiveID(r.FormValue("id")) })
			if index < 0 {
				return errMissing
			}
			deleted = d.Media[index]
			d.Media = slices.Delete(d.Media, index, index+1)
			for i := range d.Entries {
				e := &d.Entries[i]
				if e.FeaturedMedia == deleted.ID {
					e.FeaturedMedia, e.FeaturedAlt = 0, ""
					e.Updated = time.Now().UTC()
				}
			}
			return nil
		})
		if errors.Is(err, errMissing) {
			a.missing(w, r)
		} else if err != nil {
			a.report(w, r, v, err)
		} else {
			if err := os.Remove(filepath.Join(a.dir, "media", deleted.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
				a.report(w, r, v, err)
				return
			}
			redirect(w, r, "/admin/media")
		}
		return
	}
	_, err := a.saveImage(r)
	if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, "/admin/media")
	}
}

func (a *app) uploadImage(w http.ResponseWriter, r *http.Request, u account) {
	uploaded, err := a.saveImage(r)
	if err != nil {
		jsonFailure(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": uploaded.ID, "name": uploaded.Name, "url": uploaded.URL()})
}

func (a *app) saveImage(r *http.Request) (media, error) {
	file, header, err := r.FormFile("file")
	if err != nil {
		return media{}, formError("Choose an image to upload.")
	}
	defer file.Close()
	if header.Size > 10<<20 {
		return media{}, formError("Images must be 10 MB or smaller.")
	}
	var prefix [512]byte
	n, err := io.ReadFull(file, prefix[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return media{}, formError("The image could not be read.")
	}
	mediaType := http.DetectContentType(prefix[:n])
	extension, allowed := imageTypes[mediaType]
	if !allowed {
		return media{}, formError("Choose a JPEG, PNG, GIF, or WebP image.")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return media{}, err
	}
	filename := randomToken() + extension
	path := filepath.Join(a.dir, "media", filename)
	destination, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return media{}, err
	}
	size, err := io.Copy(destination, file)
	if closeErr := destination.Close(); err == nil {
		err = closeErr
	}
	var uploaded media
	if err == nil {
		err = a.store.update(func(d *database) error {
			uploaded = media{ID: d.id(), Name: header.Filename, File: filename, MIME: mediaType, Size: size, Created: time.Now().UTC()}
			d.Media = append(d.Media, uploaded)
			return nil
		})
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return uploaded, err
}

func (a *app) serveMedia(w http.ResponseWriter, r *http.Request) {
	for _, m := range a.store.read().Media {
		if m.File == r.PathValue("file") {
			w.Header().Set("Content-Type", m.MIME)
			w.Header().Set("Cache-Control", "public, max-age=3600")
			http.ServeFile(w, r, filepath.Join(a.dir, "media", m.File))
			return
		}
	}
	a.missing(w, r)
}

func (a *app) users(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role != "admin" {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-users", Title: "Users", Section: "users", User: u, Users: a.store.read().Users}
	if r.Method == http.MethodGet {
		a.render(w, r, http.StatusOK, v)
		return
	}
	role := r.FormValue("role")
	id := positiveID(r.FormValue("id"))
	username := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	name := strings.TrimSpace(r.FormValue("name"))
	password := r.FormValue("password")
	if id == 0 && (!usernamePattern.MatchString(username) || !validPassword(password) || name == "" || len(name) > 100) {
		a.report(w, r, v, formError("Choose a display name, a valid username, and a password of 12 to 256 characters."))
		return
	}
	if !slices.Contains([]string{"admin", "editor", "author"}, role) || u.ID == id {
		a.report(w, r, v, formError("Choose a valid role for another account."))
		return
	}
	var salt, digest string
	if id == 0 {
		salt = randomToken()
		digest = passwordDigest(password, salt)
	}
	err := a.store.update(func(d *database) error {
		current, ok := d.user(u.ID)
		if !ok || current.Role != "admin" {
			return errMissing
		}
		if id == 0 {
			if slices.ContainsFunc(d.Users, func(other account) bool { return other.Username == username }) {
				return formError("This username is already registered.")
			}
			d.Users = append(d.Users, account{ID: d.id(), Username: username, Name: name, Salt: salt, Password: digest, Role: role})
			return nil
		}
		index := slices.IndexFunc(d.Users, func(other account) bool { return other.ID == id })
		if index < 0 {
			return errMissing
		}
		d.Users[index].Role = role
		return nil
	})
	if errors.Is(err, errMissing) {
		a.missing(w, r)
	} else if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, "/admin/users")
	}
}

func (a *app) profile(w http.ResponseWriter, r *http.Request, u account) {
	v := view{Page: "admin-profile", Title: "Profile", Section: "profile", User: u}
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("saved") == "1" {
			v.Notice = "Profile saved."
		}
		a.render(w, r, http.StatusOK, v)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	password := r.FormValue("password")
	if name == "" || len(name) > 100 {
		a.report(w, r, v, formError("Enter a display name of up to 100 characters."))
		return
	}
	var salt, digest string
	if password != "" {
		current := r.FormValue("current")
		if !validPassword(password) || !validPassword(current) || !equalSecret(passwordDigest(current, u.Salt), u.Password) {
			a.report(w, r, v, formError("Enter your current password and a new password of 12 to 256 characters."))
			return
		}
		salt = randomToken()
		digest = passwordDigest(password, salt)
	}
	c, _ := r.Cookie(sessionCookie)
	keep := tokenHash(c.Value)
	err := a.store.update(func(d *database) error {
		for index, other := range d.Users {
			if other.ID != u.ID {
				continue
			}
			if salt != "" {
				if d.Users[index].Password != u.Password {
					return formError("Your password changed. Reload this page and try again.")
				}
				d.Users[index].Salt, d.Users[index].Password = salt, digest
				for key, session := range d.Sessions {
					if session.User == u.ID && key != keep {
						delete(d.Sessions, key)
					}
				}
			}
			d.Users[index].Name = name
			return nil
		}
		return fmt.Errorf("profile: %w", errMissing)
	})
	if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, "/admin/profile?saved=1")
	}
}
