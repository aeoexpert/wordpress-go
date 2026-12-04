package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed templates/*.html static/style.css static/admin.js static/editor.js static/media-picker.js
var assets embed.FS

func assetURL(name string) string {
	contents, _ := assets.ReadFile("static/" + name)
	sum := sha256.Sum256(contents)
	return fmt.Sprintf("/static/%s?v=%x", name, sum[:6])
}

type app struct {
	store        *store
	dir          string
	setupKey     string
	secureCookie bool
	templates    *template.Template
}

type view struct {
	Page, Title, CSRF, Error, Notice, Query, Section, Filter, Taxonomy, Term, Byline string
	Settings                                                                         siteSettings
	User                                                                             account
	Menu, Entries, Revisions                                                         []entry
	Entry                                                                            entry
	Users                                                                            []account
	Comments                                                                         []comment
	Media                                                                            []media
	MediaByID                                                                        map[int]*media
	CategoryOptions                                                                  []categoryOption
	CategoryForm                                                                     category
	CategorySlugs                                                                    map[string]string
	TermDescription                                                                  string
	PostCount, PageCount, PendingCount, MediaCount                                   int
	Older, Newer                                                                     string
	CanManage, NeedSetupKey, IsAuthor                                                bool
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dir := flag.String("data", "data", "site database and media directory")
	secure := flag.Bool("secure-cookies", false, "require HTTPS for cookies when running behind a TLS proxy")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatal(err)
	}
	s, err := openStore(*dir)
	if err != nil {
		log.Fatal(err)
	}
	a := newApp(s, *dir)
	a.setupKey = os.Getenv("WORDPRESS_GO_SETUP_KEY")
	a.secureCookie = *secure
	if len(s.read().Users) == 0 && a.setupKey == "" && host != "localhost" && !net.ParseIP(host).IsLoopback() {
		log.Fatal("set WORDPRESS_GO_SETUP_KEY before listening on a public address during setup")
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           a.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	log.Printf("WordPress Go listening at http://%s", *addr)
	log.Fatal(server.ListenAndServe())
}

func newApp(s *store, dir string) *app {
	funcs := template.FuncMap{
		"asset": assetURL,
		"initial": func(value string) string {
			for _, letter := range value {
				return strings.ToUpper(string(letter))
			}
			return "W"
		},
		"body":           renderBody,
		"summary":        func(e entry) string { return summary(e) },
		"join":           func(values []string) string { return strings.Join(values, ", ") },
		"slug":           slugify,
		"lower":          strings.ToLower,
		"revisionNumber": func(index int) int { return index + 1 },
		"version":        func(value time.Time) string { return value.Format(time.RFC3339Nano) },
		"uploadMB":       func(size int64) string { return fmt.Sprintf("%.2f MB", float64(size)/(1<<20)) },
		"date":           func(value time.Time) string { return value.Format("Jan 2, 2006") },
		"datetime": func(value time.Time) string {
			if value.IsZero() {
				return ""
			}
			return value.UTC().Format("2006-01-02T15:04")
		},
		"visibleStatus": func(e entry) string {
			if e.Public(time.Now()) {
				return "published"
			}
			return e.Status
		},
	}
	return &app{store: s, dir: dir, templates: template.Must(template.New("").Funcs(funcs).ParseFS(assets, "templates/*.html"))}
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /post/{slug}", a.publicEntry)
	mux.HandleFunc("GET /page/{slug}", a.publicEntry)
	mux.HandleFunc("GET /blog", a.blog)
	mux.HandleFunc("GET /category/{term}", a.blog)
	mux.HandleFunc("GET /tag/{term}", a.blog)
	mux.HandleFunc("POST /post/{slug}/comments", a.addComment)
	mux.HandleFunc("POST /page/{slug}/comments", a.addComment)
	mux.HandleFunc("GET /feed.xml", a.feed)
	mux.HandleFunc("GET /sitemap.xml", a.sitemap)
	mux.HandleFunc("GET /wp-json/wp/v2/{resource}", a.api)
	mux.HandleFunc("GET /wp-json/wp/v2/{resource}/{id}", a.api)
	mux.HandleFunc("GET /media/{file}", a.serveMedia)
	static := http.FileServerFS(assets)
	mux.Handle("GET /static/style.css", static)
	mux.Handle("GET /static/admin.js", static)
	mux.Handle("GET /static/editor.js", static)
	mux.Handle("GET /static/media-picker.js", static)
	mux.HandleFunc("GET /setup", a.setup)
	mux.HandleFunc("POST /setup", a.setup)
	mux.HandleFunc("GET /login", a.login)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("POST /logout", a.require(a.logout))
	mux.HandleFunc("GET /admin", a.require(a.dashboard))
	mux.HandleFunc("GET /admin/preview/{id}", a.require(a.preview))
	mux.HandleFunc("GET /wp-admin/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /admin/content/{kind}", a.require(a.entries))
	mux.HandleFunc("GET /admin/content/{kind}/new", a.require(a.entryForm))
	mux.HandleFunc("GET /admin/content/{kind}/{id}", a.require(a.entryForm))
	mux.HandleFunc("POST /admin/content/{kind}/new", a.require(a.saveEntry))
	mux.HandleFunc("POST /admin/content/{kind}/{id}", a.require(a.saveEntry))
	mux.HandleFunc("GET /admin/categories", a.require(a.categories))
	mux.HandleFunc("POST /admin/categories", a.require(a.categories))
	mux.HandleFunc("GET /admin/comments", a.require(a.moderate))
	mux.HandleFunc("POST /admin/comments", a.require(a.moderate))
	mux.HandleFunc("GET /admin/media", a.require(a.mediaLibrary))
	mux.HandleFunc("POST /admin/media", a.require(a.mediaLibrary))
	mux.HandleFunc("POST /admin/media/upload", a.require(a.uploadImage))
	mux.HandleFunc("GET /admin/settings", a.require(a.settings))
	mux.HandleFunc("POST /admin/settings", a.require(a.settings))
	mux.HandleFunc("GET /admin/users", a.require(a.users))
	mux.HandleFunc("POST /admin/users", a.require(a.users))
	mux.HandleFunc("GET /admin/profile", a.require(a.profile))
	mux.HandleFunc("POST /admin/profile", a.require(a.profile))
	mux.HandleFunc("GET /admin/tools", a.require(a.transfer))
	mux.HandleFunc("POST /admin/tools", a.require(a.transfer))
	mux.HandleFunc("GET /admin/export", a.require(a.exportWXR))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		a.render(w, r, http.StatusNotFound, view{Page: "missing", Title: "Page not found"})
	})
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' https:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			limit := int64(1 << 20)
			if r.URL.Path == "/admin/media" || r.URL.Path == "/admin/media/upload" || r.URL.Path == "/admin/tools" {
				limit = 20 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		protected.ServeHTTP(w, r)
	})
}

func (a *app) render(w http.ResponseWriter, r *http.Request, status int, v view) {
	d := a.store.read()
	v.Settings = d.Settings
	if v.Settings.Title == "" {
		v.Settings.Title = "WordPress Go"
	}
	if v.Settings.Theme == "" {
		v.Settings.Theme = "linen"
	}
	if v.User.ID == 0 {
		v.User, _ = a.currentUser(r, d)
	}
	v.CanManage = v.User.Role == "admin" || v.User.Role == "editor"
	v.IsAuthor = v.User.Role == "author"
	v.CSRF = a.csrfCookie(w, r)
	v.MediaByID = make(map[int]*media, len(d.Media))
	for _, m := range d.Media {
		v.MediaByID[m.ID] = &m
	}
	v.CategoryOptions = d.categoryOptions(v.Entry.Categories)
	v.CategorySlugs = make(map[string]string, len(d.Categories))
	for _, c := range d.Categories {
		v.CategorySlugs[strings.ToLower(c.Name)] = c.Slug
	}
	for _, e := range d.Entries {
		if e.Kind == "page" && e.Menu && e.ID != d.Settings.Home && e.Public(time.Now()) {
			v.Menu = append(v.Menu, e)
		}
	}
	name := "public"
	if strings.HasPrefix(v.Page, "admin-") {
		name = "admin"
	} else if v.Page == "login" || v.Page == "setup" {
		name = "auth"
	}
	var output bytes.Buffer
	if err := a.templates.ExecuteTemplate(&output, name, v); err != nil {
		log.Printf("render %s: %v", v.Page, err)
		http.Error(w, "Could not render the page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_, _ = w.Write(output.Bytes())
}

func randomToken() string {
	var token [32]byte
	_, _ = rand.Read(token[:])
	return hex.EncodeToString(token[:])
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func positiveID(value string) int {
	id, _ := strconv.Atoi(value)
	return max(0, id)
}

type formError string

func (e formError) Error() string { return string(e) }

func (a *app) report(w http.ResponseWriter, r *http.Request, v view, err error) {
	var validation formError
	if errors.As(err, &validation) {
		v.Error = validation.Error()
		a.render(w, r, http.StatusBadRequest, v)
		return
	}
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	a.render(w, r, http.StatusInternalServerError, view{Page: "missing", Title: "Something went wrong"})
}

func redirect(w http.ResponseWriter, r *http.Request, path string) {
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func (a *app) missing(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusNotFound, view{Page: "missing", Title: "Page not found"})
}

func entryPath(e entry) string { return fmt.Sprintf("/admin/content/%s/%d", e.Kind, e.ID) }
