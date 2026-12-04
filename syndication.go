package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

func siteURL(r *http.Request, d database) string {
	if d.Settings.URL != "" {
		return d.Settings.URL
	}
	protocol := "http"
	if r.TLS != nil {
		protocol = "https"
	}
	return protocol + "://" + r.Host
}

func writeXML(w http.ResponseWriter, contentType string, value any) {
	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	_ = encoder.Encode(value)
}

type rssItem struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	GUID        string    `xml:"guid"`
	Description string    `xml:"description"`
	Excerpt     string    `xml:"excerpt:encoded,omitempty"`
	Date        string    `xml:"pubDate,omitempty"`
	Body        string    `xml:"content:encoded,omitempty"`
	ID          int       `xml:"wp:post_id,omitempty"`
	Slug        string    `xml:"wp:post_name,omitempty"`
	Kind        string    `xml:"wp:post_type,omitempty"`
	Status      string    `xml:"wp:status,omitempty"`
	Published   string    `xml:"wp:post_date_gmt,omitempty"`
	Terms       []rssTerm `xml:"category"`
	Source      string    `xml:"wpg:source,omitempty"`
}

type rssTerm struct {
	Domain string `xml:"domain,attr,omitempty"`
	Term   string `xml:",chardata"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Version     string    `xml:"wp:wxr_version,omitempty"`
	Items       []rssItem `xml:"item"`
}

type rss struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	WP      string     `xml:"xmlns:wp,attr,omitempty"`
	Content string     `xml:"xmlns:content,attr,omitempty"`
	Excerpt string     `xml:"xmlns:excerpt,attr,omitempty"`
	WPG     string     `xml:"xmlns:wpg,attr,omitempty"`
	Channel rssChannel `xml:"channel"`
}

func (a *app) feed(w http.ResponseWriter, r *http.Request) {
	d := a.store.read()
	base := siteURL(r, d)
	channel := rssChannel{Title: d.Settings.Title, Link: base, Description: d.Settings.Tagline}
	for _, e := range published(d, "post") {
		link := base + e.URL()
		channel.Items = append(channel.Items, rssItem{Title: e.Title, Link: link, GUID: link,
			Description: summary(e), Date: e.Published.UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")})
		if len(channel.Items) == 20 {
			break
		}
	}
	writeXML(w, "application/rss+xml", rss{Version: "2.0", Channel: channel})
}

type sitemapItem struct {
	Location string `xml:"loc"`
	Updated  string `xml:"lastmod,omitempty"`
}

func (a *app) sitemap(w http.ResponseWriter, r *http.Request) {
	d := a.store.read()
	base := siteURL(r, d)
	data := struct {
		XMLName xml.Name      `xml:"urlset"`
		NS      string        `xml:"xmlns,attr"`
		URLs    []sitemapItem `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: []sitemapItem{{Location: base + "/"}}}
	for _, e := range published(d, "") {
		data.URLs = append(data.URLs, sitemapItem{Location: base + e.URL(), Updated: e.Updated.Format(time.DateOnly)})
	}
	writeXML(w, "application/xml", data)
}

func published(d database, kind string) []entry {
	result := make([]entry, 0)
	now := time.Now()
	for _, e := range d.Entries {
		if (kind == "" || e.Kind == kind) && e.Public(now) {
			result = append(result, e)
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Published.After(result[j].Published) })
	return result
}

func (a *app) api(w http.ResponseWriter, r *http.Request) {
	resource := r.PathValue("resource")
	d := a.store.read()
	var result any
	switch resource {
	case "posts", "pages":
		items := published(d, strings.TrimSuffix(resource, "s"))
		query := r.URL.Query()
		if search := query.Get("search"); search != "" {
			items = slices.DeleteFunc(items, func(e entry) bool { return !matches(e, search) })
		}
		if slug := query.Get("slug"); slug != "" {
			items = slices.DeleteFunc(items, func(e entry) bool { return e.Slug != slug })
		}
		base := siteURL(r, d)
		format := func(e entry) map[string]any {
			return map[string]any{
				"id": e.ID, "slug": e.Slug, "type": e.Kind, "status": "publish", "link": base + e.URL(),
				"date": e.Published.UTC().Format("2006-01-02T15:04:05"), "modified": e.Updated.UTC().Format("2006-01-02T15:04:05"),
				"title":   map[string]string{"rendered": html.EscapeString(e.Title)},
				"content": map[string]any{"rendered": string(renderBody(e.Body)), "protected": false},
				"excerpt": map[string]any{"rendered": "<p>" + html.EscapeString(summary(e)) + "</p>", "protected": false},
				"author":  e.Author, "featured_media": e.FeaturedMedia,
			}
		}
		if id := r.PathValue("id"); id != "" {
			for _, e := range items {
				if strconv.Itoa(e.ID) == id {
					result = format(e)
					break
				}
			}
		} else {
			size := positiveID(query.Get("per_page"))
			if size == 0 {
				size = 10
			}
			size = min(size, 100)
			w.Header().Set("X-WP-Total", strconv.Itoa(len(items)))
			w.Header().Set("X-WP-TotalPages", strconv.Itoa((len(items)+size-1)/size))
			items, _, _ = paginate(r, items, size)
			list := make([]map[string]any, 0, len(items))
			for _, e := range items {
				list = append(list, format(e))
			}
			result = list
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if result == nil {
		w.WriteHeader(http.StatusNotFound)
		result = map[string]string{"code": "not_found", "message": "Published resource not found."}
	}
	_ = json.NewEncoder(w).Encode(result)
}

type wxrItem struct {
	Title     string    `xml:"title"`
	GUID      string    `xml:"guid"`
	Content   string    `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Excerpt   string    `xml:"http://wordpress.org/export/1.2/excerpt/ encoded"`
	Source    string    `xml:"urn:wordpress-go:content source"`
	Kind      string    `xml:"post_type"`
	Status    string    `xml:"status"`
	ID        string    `xml:"post_id"`
	Slug      string    `xml:"post_name"`
	Published string    `xml:"post_date_gmt"`
	Terms     []rssTerm `xml:"category"`
}

var (
	wpComments = regexp.MustCompile("(?s)<!--.*?-->")
	wpNonText  = regexp.MustCompile("(?is)<(?:script|style)[^>]*>.*?</(?:script|style)\\s*>")
	wpBreak    = regexp.MustCompile("(?i)<(?:br\\s*/?|/p|/div|/h[1-6]|/li|/blockquote)>")
	wpTag      = regexp.MustCompile("<[^>]+>")
)

func wpText(value string) string {
	value = wpComments.ReplaceAllString(value, "")
	value = wpNonText.ReplaceAllString(value, "")
	value = wpBreak.ReplaceAllString(value, "\n\n")
	value = wpTag.ReplaceAllString(value, "")
	return strings.TrimSpace(html.UnescapeString(value))
}

func (a *app) transfer(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role != "admin" {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-tools", Title: "Import and export", Section: "tools", User: u}
	if r.Method == http.MethodGet {
		if imported := r.URL.Query().Get("imported"); imported != "" {
			v.Notice = fmt.Sprintf("Imported %d posts and pages.", positiveID(imported))
		}
		a.render(w, r, http.StatusOK, v)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		a.report(w, r, v, formError("Select a WordPress XML export file."))
		return
	}
	defer file.Close()
	count, err := a.importWXR(file, u.ID, r.FormValue("keep_status") == "1")
	if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, fmt.Sprintf("/admin/tools?imported=%d", count))
	}
}

func (a *app) importWXR(file io.Reader, author int, keepStatus bool) (int, error) {
	var document struct {
		XMLName xml.Name  `xml:"rss"`
		Source  string    `xml:"channel>link"`
		Version string    `xml:"channel>wxr_version"`
		Items   []wxrItem `xml:"channel>item"`
	}
	decoder := xml.NewDecoder(file)
	if err := decoder.Decode(&document); err != nil || document.Version == "" {
		return 0, formError("The file is not a valid WordPress WXR export.")
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if data, ok := token.(xml.CharData); err == nil && ok && strings.TrimSpace(string(data)) == "" {
			continue
		}
		if _, ok := token.(xml.Comment); err == nil && ok {
			continue
		}
		return 0, formError("The export contains unexpected data after the RSS document.")
	}
	count := 0
	now := time.Now().UTC()
	err := a.store.update(func(d *database) error {
		existing := make(map[string]bool, len(d.Entries))
		for _, e := range d.Entries {
			if e.ImportedFrom != "" {
				existing[e.ImportedFrom] = true
			}
		}
		for _, item := range document.Items {
			if !validKind(item.Kind) || strings.TrimSpace(item.Title) == "" {
				continue
			}
			key := item.GUID
			if key == "" {
				if item.ID != "" {
					key = document.Source + "#" + item.ID
				} else {
					key = tokenHash(document.Source + "\n" + item.Kind + "\n" + item.Title + "\n" + item.Content)
				}
			}
			if existing[key] {
				continue
			}
			existing[key] = true
			e := entry{ID: d.id(), Author: author, Kind: item.Kind, Title: item.Title, Slug: slugify(item.Slug),
				Body: wpText(item.Content), Excerpt: wpText(item.Excerpt), Status: "draft", ImportedFrom: key, Created: now, Updated: now}
			if item.Source != "" {
				e.Body = item.Source
			}
			if e.Slug == "" {
				e.Slug = slugify(e.Title)
			}
			if keepStatus && (item.Status == "publish" || item.Status == "future") {
				e.Published, _ = time.Parse("2006-01-02 15:04:05", item.Published)
				switch {
				case item.Status == "future" && e.Published.After(now):
					e.Status = "scheduled"
				case item.Status == "publish":
					e.Status = "published"
					if e.Published.IsZero() || e.Published.After(now) {
						e.Published = now
					}
				default:
					e.Published = time.Time{}
				}
			}
			for _, term := range item.Terms {
				switch term.Domain {
				case "category":
					e.Categories = append(e.Categories, term.Term)
				case "post_tag":
					e.Tags = append(e.Tags, term.Term)
				}
			}
			e.Slug = uniqueSlug(d, e)
			d.ensureCategories(e.Categories)
			d.Entries = append(d.Entries, e)
			count++
		}
		return nil
	})
	return count, err
}

func (a *app) exportWXR(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role != "admin" {
		a.missing(w, r)
		return
	}
	d := a.store.read()
	base := siteURL(r, d)
	channel := rssChannel{Title: d.Settings.Title, Link: base, Description: d.Settings.Tagline, Version: "1.2"}
	for _, e := range d.Entries {
		if e.Status == "trash" {
			continue
		}
		status := "draft"
		if e.Public(time.Now()) {
			status = "publish"
		} else if e.Status == "scheduled" {
			status = "future"
		}
		item := rssItem{Title: e.Title, Link: base + e.URL(), GUID: base + e.URL(), Description: e.Excerpt, Excerpt: e.Excerpt,
			Body: string(renderBody(e.Body)), Source: e.Body, ID: e.ID, Slug: e.Slug, Kind: e.Kind, Status: status,
			Published: e.Published.UTC().Format("2006-01-02 15:04:05")}
		if e.ImportedFrom != "" {
			item.GUID = e.ImportedFrom
		}
		for _, term := range e.Categories {
			item.Terms = append(item.Terms, rssTerm{Domain: "category", Term: term})
		}
		for _, term := range e.Tags {
			item.Terms = append(item.Terms, rssTerm{Domain: "post_tag", Term: term})
		}
		channel.Items = append(channel.Items, item)
	}
	w.Header().Set("Content-Disposition", "attachment; filename=wordpress-go.xml")
	w.Header().Set("Cache-Control", "private, no-store")
	writeXML(w, "application/xml", rss{Version: "2.0", WP: "http://wordpress.org/export/1.2/",
		Content: "http://purl.org/rss/1.0/modules/content/", Excerpt: "http://wordpress.org/export/1.2/excerpt/",
		WPG: "urn:wordpress-go:content", Channel: channel})
}
