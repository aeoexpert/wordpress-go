package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

type browser struct {
	t      *testing.T
	client *http.Client
	root   string
}

func (b browser) request(method, path, contentType string, payload io.Reader, want int) (string, string) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.root+path, payload)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	response, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	if response.StatusCode != want {
		b.t.Fatalf("%s %s: status %d, want %d\n%s", method, path, response.StatusCode, want, raw)
	}
	return string(raw), response.Header.Get("Location")
}

func (b browser) get(path string) string {
	b.t.Helper()
	body, _ := b.request(http.MethodGet, path, "", nil, http.StatusOK)
	return body
}

func (b browser) post(path string, values url.Values, want int) string {
	b.t.Helper()
	_, location := b.request(http.MethodPost, path, "application/x-www-form-urlencoded", strings.NewReader(values.Encode()), want)
	return location
}

func (b browser) upload(path, page, name string, content []byte, values url.Values, status int) {
	b.t.Helper()
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	if err := writer.WriteField("csrf", hidden(b.t, page, "csrf")); err != nil {
		b.t.Fatal(err)
	}
	for key := range values {
		if err := writer.WriteField(key, values.Get(key)); err != nil {
			b.t.Fatal(err)
		}
	}
	file, err := writer.CreateFormFile("file", name)
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := file.Write(content); err != nil {
		b.t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		b.t.Fatal(err)
	}
	b.request(http.MethodPost, path, writer.FormDataContentType(), &data, status)
}

func hidden(t *testing.T, page, name string) string {
	t.Helper()
	match := regexp.MustCompile(`name="` + name + `" value="([^"]+)"`).FindStringSubmatch(page)
	if len(match) != 2 {
		t.Fatalf("missing %s field\n%s", name, page)
	}
	return match[1]
}

func contains(t *testing.T, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Fatalf("missing %q in %s", part, text)
	}
}

func connect(t *testing.T, root string) browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return browser{t: t, root: root, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

func TestSiteWorkflow(t *testing.T) {
	directory := t.TempDir()
	s, err := openStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(newApp(s, directory).routes())
	defer server.Close()
	admin := connect(t, server.URL)
	public := connect(t, server.URL)

	admin.request(http.MethodGet, "/", "", nil, http.StatusSeeOther)
	admin.post("/setup", url.Values{
		"csrf": {hidden(t, admin.get("/setup"), "csrf")}, "title": {"Field Notes"},
		"username": {"owner"}, "password": {"initial-password-32"},
	}, http.StatusSeeOther)
	contains(t, admin.get("/admin"), "Recent activity")
	public.request(http.MethodGet, "/admin", "", nil, http.StatusSeeOther)
	admin.post("/admin/content/post/new", url.Values{"title": {"Missing token"}}, http.StatusForbidden)

	newPost := "/admin/content/post/new"
	path := admin.post(newPost, url.Values{
		"csrf": {hidden(t, admin.get(newPost), "csrf")}, "title": {"Hello world"},
		"action": {"save"}, "status": {"draft"}, "body": {"## First draft"}, "categories": {"Notes"},
	}, http.StatusSeeOther)
	public.request(http.MethodGet, "/post/hello-world", "", nil, http.StatusNotFound)
	entry := admin.get(path)
	editPath, _, _ := strings.Cut(path, "?")
	admin.post(editPath, url.Values{
		"csrf": {hidden(t, entry, "csrf")}, "version": {hidden(t, entry, "version")},
		"title": {"Hello world"}, "body": {"## Welcome\n\nA **Go** post. <script>x</script>\n\n[unsafe](javascript:alert)"},
		"status": {"published"}, "action": {"save"}, "categories": {"Notes"}, "tags": {"Go"}, "comments": {"1"},
	}, http.StatusSeeOther)
	postPath := "/post/hello-world"
	post := public.get(postPath)
	contains(t, post, "<strong>Go</strong>")
	contains(t, post, "&lt;script&gt;")
	if strings.Contains(post, `href="javascript:`) {
		t.Fatal("unsafe link emitted")
	}
	contains(t, public.get("/blog?q=welcome"), "Hello world")
	contains(t, public.get("/category/notes"), "Hello world")
	contains(t, public.get("/tag/go"), "Hello world")
	contains(t, public.get("/feed.xml"), "Hello world")
	contains(t, public.get("/sitemap.xml"), postPath)
	var list []struct{ ID int }
	if err := json.Unmarshal([]byte(public.get("/wp-json/wp/v2/posts?slug=hello-world")), &list); err != nil || len(list) != 1 {
		t.Fatalf("published API: %v, %+v", err, list)
	}

	public.post(postPath+"/comments", url.Values{
		"csrf": {hidden(t, post, "csrf")}, "name": {"Reader"}, "body": {"Excellent read."},
	}, http.StatusSeeOther)
	if strings.Contains(public.get(postPath), "Excellent read.") {
		t.Fatal("unmoderated comment is public")
	}
	commentPage := admin.get("/admin/comments")
	admin.post("/admin/comments", url.Values{
		"csrf": {hidden(t, commentPage, "csrf")}, "id": {hidden(t, commentPage, "id")}, "action": {"approved"},
	}, http.StatusSeeOther)
	contains(t, public.get(postPath), "Excellent read.")

	stale := admin.get(editPath)
	for _, action := range []string{"revision", "trash", "untrash"} {
		edit := admin.get(editPath)
		admin.post(editPath, url.Values{
			"csrf": {hidden(t, edit, "csrf")}, "version": {hidden(t, edit, "version")}, "action": {action}, "revision": {"1"},
		}, http.StatusSeeOther)
		if action == "trash" {
			public.request(http.MethodGet, postPath, "", nil, http.StatusNotFound)
		}
	}
	contains(t, public.get(postPath), "<h2>First draft</h2>")
	admin.post(editPath, url.Values{
		"csrf": {hidden(t, stale, "csrf")}, "version": {hidden(t, stale, "version")}, "action": {"trash"},
	}, http.StatusBadRequest)

	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	admin.upload("/admin/media", admin.get("/admin/media"), "sample.png", photo.Bytes(), nil, http.StatusSeeOther)
	contains(t, admin.get("/admin/media"), "sample.png")
	imagePath := s.read().Media[0].URL()
	public.get(imagePath)
	admin.upload("/admin/media", admin.get("/admin/media"), "fake.png", []byte("<script>oops</script>"), nil, http.StatusBadRequest)

	pagePath := "/admin/content/page/new"
	admin.post(pagePath, url.Values{
		"csrf": {hidden(t, admin.get(pagePath), "csrf")}, "title": {"About"}, "action": {"save"},
		"status": {"published"}, "body": {"The front page."}, "menu": {"1"},
	}, http.StatusSeeOther)
	d := s.read()
	home := d.Entries[len(d.Entries)-1]
	admin.post("/admin/settings", url.Values{
		"csrf": {hidden(t, admin.get("/admin/settings"), "csrf")}, "title": {"Field Notes"}, "theme": {"ink"},
		"home": {fmt.Sprint(home.ID)}, "comments": {"1"},
	}, http.StatusSeeOther)
	contains(t, public.get("/"), "The front page.")
	contains(t, public.get("/"), "theme-ink")

	admin.post("/admin/users", url.Values{
		"csrf": {hidden(t, admin.get("/admin/users"), "csrf")}, "role": {"author"}, "name": {"Staff"},
		"username": {"staff"}, "password": {"author-password-32"},
	}, http.StatusSeeOther)
	author := connect(t, server.URL)
	author.post("/login", url.Values{
		"csrf": {hidden(t, author.get("/login"), "csrf")}, "username": {"staff"}, "password": {"author-password-32"},
	}, http.StatusSeeOther)
	author.request(http.MethodGet, editPath, "", nil, http.StatusNotFound)
	author.request(http.MethodGet, pagePath, "", nil, http.StatusNotFound)
	author.request(http.MethodGet, "/admin/settings", "", nil, http.StatusNotFound)
	author.post("/logout", url.Values{"csrf": {hidden(t, author.get("/admin/profile"), "csrf")}}, http.StatusSeeOther)
	author.request(http.MethodGet, "/admin", "", nil, http.StatusSeeOther)

	exported := admin.get("/admin/export")
	var data any
	if err := xml.Unmarshal([]byte(exported), &data); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	admin.upload("/admin/tools", admin.get("/admin/tools"), "content.xml", []byte(exported), nil, http.StatusSeeOther)
	admin.upload("/admin/tools", admin.get("/admin/tools"), "content.xml", []byte(exported), nil, http.StatusSeeOther)
	reopened, err := openStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	readBack := reopened.read()
	if len(readBack.Entries) != 4 || readBack.Settings.Home != home.ID || len(readBack.Media) != 1 || len(readBack.Comments) != 1 {
		t.Fatalf("unexpected persisted data: %d entries, %d media, %d comments, homepage %d",
			len(readBack.Entries), len(readBack.Media), len(readBack.Comments), readBack.Settings.Home)
	}
	if got := readBack.Entries[2]; got.Status != "draft" || !strings.Contains(got.Body, "## First draft") {
		t.Fatalf("unexpected round trip: %+v", got)
	}
}

func TestScheduledVisibility(t *testing.T) {
	date := time.Date(2030, 7, 1, 12, 0, 0, 0, time.UTC)
	scheduled := entry{Status: "scheduled", Published: date}
	if scheduled.Public(date.Add(-time.Second)) || !scheduled.Public(date) {
		t.Fatal("scheduled content must become public at its publication time")
	}
}
