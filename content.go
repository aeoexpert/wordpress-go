package main

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

func slugify(value string) string {
	var b strings.Builder
	separator := false
	for _, c := range strings.ToLower(value) {
		if unicode.IsLetter(c) || unicode.IsNumber(c) {
			if separator && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(c)
			separator = false
		} else {
			separator = true
		}
		if b.Len() >= 100 {
			break
		}
	}
	return b.String()
}

func uniqueSlug(d *database, e entry) string {
	base := e.Slug
	if base == "" {
		base = "entry"
	}
	for n, candidate := 2, base; ; n++ {
		if !slices.ContainsFunc(d.Entries, func(other entry) bool {
			return other.ID != e.ID && other.Kind == e.Kind && other.Slug == candidate
		}) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
}

func terms(input string) []string {
	var result []string
	seen := map[string]bool{}
	for _, term := range strings.Split(input, ",") {
		term = strings.TrimSpace(term)
		key := slugify(term)
		if key != "" && len(term) <= 100 && !seen[key] {
			result = append(result, term)
			seen[key] = true
			if len(result) == 30 {
				break
			}
		}
	}
	return result
}

func canEdit(u account, e entry) bool {
	return u.Role == "admin" || u.Role == "editor" || (e.Kind == "post" && e.Author == u.ID)
}

func validKind(kind string) bool { return kind == "post" || kind == "page" }

func publicBySlug(d database, kind, slug string) (entry, bool) {
	for _, e := range d.Entries {
		if e.Kind == kind && e.Slug == slug && e.Public(time.Now()) {
			return e, true
		}
	}
	return entry{}, false
}

func (a *app) home(w http.ResponseWriter, r *http.Request) {
	d := a.store.read()
	if len(d.Users) == 0 {
		redirect(w, r, "/setup")
		return
	}
	if r.URL.Query().Get("q") == "" {
		if e, ok := d.entry(d.Settings.Home); ok && e.Public(time.Now()) {
			a.showEntry(w, r, e, false)
			return
		}
	}
	a.blog(w, r)
}

func (a *app) blog(w http.ResponseWriter, r *http.Request) {
	d := a.store.read()
	v := view{Page: "blog", Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	term := r.PathValue("term")
	var categoryID int
	if term != "" {
		v.Taxonomy = strings.Split(r.URL.Path, "/")[1]
		v.Term = term
		v.Title = "Posts filed under " + term
		if v.Taxonomy == "category" {
			for _, c := range d.Categories {
				if c.Slug == term {
					categoryID = c.ID
					v.Term, v.Title = c.Name, "Posts filed under "+c.Name
					v.TermDescription = c.Description
					break
				}
			}
		}
	} else if v.Query != "" {
		v.Title = "Search results"
	}
	now := time.Now()
	for _, e := range d.Entries {
		if !e.Public(now) || (e.Kind != "post" && (v.Query == "" || term != "")) || !matches(e, v.Query) {
			continue
		}
		if categoryID != 0 {
			if !slices.ContainsFunc(e.Categories, func(name string) bool { return d.insideCategory(name, categoryID) }) {
				continue
			}
		} else if term != "" {
			values := e.Categories
			if v.Taxonomy == "tag" {
				values = e.Tags
			}
			index := slices.IndexFunc(values, func(value string) bool { return slugify(value) == term })
			if index < 0 {
				continue
			}
			v.Term = values[index]
			v.Title = "Posts filed under " + v.Term
		}
		v.Entries = append(v.Entries, e)
	}
	sort.Slice(v.Entries, func(i, j int) bool { return v.Entries[i].Published.After(v.Entries[j].Published) })
	v.Entries, v.Newer, v.Older = paginate(r, v.Entries, 9)
	a.render(w, r, http.StatusOK, v)
}

func matches(e entry, q string) bool {
	return strings.Contains(strings.ToLower(e.Title+" "+e.Body+" "+e.Excerpt+" "+strings.Join(e.Tags, " ")+" "+strings.Join(e.Categories, " ")), strings.ToLower(q))
}

func paginate(r *http.Request, entries []entry, size int) ([]entry, string, string) {
	page := max(1, positiveID(r.URL.Query().Get("page")))
	query := r.URL.Query()
	link := func(target int) string {
		query.Set("page", fmt.Sprint(target))
		return r.URL.EscapedPath() + "?" + query.Encode()
	}
	var newer, older string
	if page > 1 {
		newer = link(page - 1)
	}
	if page-1 > len(entries)/size {
		return nil, newer, ""
	}
	start := (page - 1) * size
	end := min(start+size, len(entries))
	if end < len(entries) {
		older = link(page + 1)
	}
	return entries[start:end], newer, older
}

func (a *app) publicEntry(w http.ResponseWriter, r *http.Request) {
	kind := strings.Split(r.URL.Path, "/")[1]
	e, ok := publicBySlug(a.store.read(), kind, r.PathValue("slug"))
	if !ok {
		a.missing(w, r)
		return
	}
	a.showEntry(w, r, e, false)
}

func (a *app) preview(w http.ResponseWriter, r *http.Request, u account) {
	e, ok := a.store.read().entry(positiveID(r.PathValue("id")))
	if !ok || !canEdit(u, e) {
		a.missing(w, r)
		return
	}
	a.showEntry(w, r, e, true)
}

func (a *app) showEntry(w http.ResponseWriter, r *http.Request, e entry, preview bool) {
	d := a.store.read()
	v := view{Page: "reader", Title: e.Title, Entry: e}
	if author, ok := d.user(e.Author); ok {
		v.Byline = author.Name
	}
	for _, c := range d.Comments {
		if c.Entry == e.ID && c.Status == "approved" {
			v.Comments = append(v.Comments, c)
		}
	}
	if preview {
		v.Entry.Comments = false
		v.Notice = "Preview of the last saved version"
	} else if r.URL.Query().Get("comment") == "pending" {
		v.Notice = "Your comment is awaiting moderation."
	}
	a.render(w, r, http.StatusOK, v)
}

func (a *app) entries(w http.ResponseWriter, r *http.Request, u account) {
	kind := r.PathValue("kind")
	if !validKind(kind) || (u.Role == "author" && kind == "page") {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-content", Title: strings.ToUpper(kind[:1]) + kind[1:] + "s", Section: kind, User: u,
		Filter: r.URL.Query().Get("status"), Query: r.URL.Query().Get("q")}
	for _, e := range a.store.read().Entries {
		status := e.Status
		if e.Public(time.Now()) {
			status = "published"
		}
		if e.Kind == kind && canEdit(u, e) && matches(e, v.Query) &&
			((v.Filter == "" && status != "trash") || v.Filter == status) {
			v.Entries = append(v.Entries, e)
		}
	}
	sort.Slice(v.Entries, func(i, j int) bool { return v.Entries[i].Updated.After(v.Entries[j].Updated) })
	v.Entries, v.Newer, v.Older = paginate(r, v.Entries, 25)
	a.render(w, r, http.StatusOK, v)
}

func (a *app) editorView(r *http.Request, u account) (view, bool) {
	kind := r.PathValue("kind")
	if !validKind(kind) || (kind == "page" && u.Role == "author") {
		return view{}, false
	}
	d := a.store.read()
	v := view{Page: "admin-editor", Title: "New " + kind, Section: kind, User: u, Media: d.Media,
		Entry: entry{Kind: kind, Status: "draft", Comments: kind == "post"}}
	if r.PathValue("id") == "" {
		return v, true
	}
	e, ok := d.entry(positiveID(r.PathValue("id")))
	if !ok || e.Kind != kind || !canEdit(u, e) {
		return view{}, false
	}
	v.Entry = e
	v.Title = "Edit " + kind
	v.Revisions = slices.Clone(d.Revisions[e.ID])
	slices.Reverse(v.Revisions)
	if r.URL.Query().Get("saved") == "1" {
		v.Notice = "Changes saved."
	}
	return v, true
}

func (a *app) entryForm(w http.ResponseWriter, r *http.Request, u account) {
	v, ok := a.editorView(r, u)
	if !ok {
		a.missing(w, r)
		return
	}
	a.render(w, r, http.StatusOK, v)
}

func (a *app) saveEntry(w http.ResponseWriter, r *http.Request, u account) {
	v, ok := a.editorView(r, u)
	if !ok {
		a.missing(w, r)
		return
	}
	e := v.Entry
	now := time.Now().UTC()
	action := r.FormValue("action")
	if action == "save" {
		e.Title = strings.TrimSpace(r.FormValue("title"))
		e.Slug = slugify(r.FormValue("slug"))
		if e.Slug == "" {
			e.Slug = slugify(e.Title)
		}
		e.Body = r.FormValue("body")
		e.Excerpt = strings.TrimSpace(r.FormValue("excerpt"))
		if r.PostForm.Has("category_picker") {
			e.Categories, _ = assignCategories(a.store.read(), r)
		} else {
			e.Categories = terms(r.FormValue("categories"))
		}
		if r.PostForm.Has("featured_media") {
			e.FeaturedMedia = positiveID(r.FormValue("featured_media"))
			e.FeaturedAlt = strings.TrimSpace(r.FormValue("featured_alt"))
		}
		e.Tags = terms(r.FormValue("tags"))
		e.Status = r.FormValue("status")
		e.Comments = r.FormValue("comments") == "1"
		e.Menu = e.Kind == "page" && r.FormValue("menu") == "1"
		e.Published = time.Time{}
		if raw := r.FormValue("published"); raw != "" {
			e.Published, _ = time.Parse("2006-01-02T15:04", raw)
		}
		v.Entry = e
		if e.Title == "" || len(e.Title) > 200 || len(e.Excerpt) > 1000 || len(e.FeaturedAlt) > 500 || len(e.Body) > 500000 ||
			(e.Status != "draft" && e.Status != "published" && e.Status != "scheduled") {
			a.report(w, r, v, formError("Enter a title and choose a valid publication status."))
			return
		}
		if e.Status == "scheduled" && !e.Published.After(now) {
			a.report(w, r, v, formError("Choose a future publication date in UTC."))
			return
		}
		if e.Status == "published" && (e.Published.IsZero() || e.Published.After(now)) {
			e.Published = now
		}
	}
	err := a.store.update(func(d *database) error {
		if action == "save" {
			if r.PostForm.Has("category_picker") {
				selected, err := assignCategories(*d, r)
				if err != nil {
					return err
				}
				e.Categories = selected
			} else if u.Role == "author" {
				for _, name := range e.Categories {
					if _, found := d.categoryByName(name); !found {
						return formError("Choose an existing category.")
					}
				}
			}
			d.ensureCategories(e.Categories)
			if e.FeaturedMedia != 0 && !slices.ContainsFunc(d.Media, func(m media) bool { return m.ID == e.FeaturedMedia }) {
				return formError("The featured image is unavailable. Choose another image.")
			}
		}
		if e.ID == 0 {
			if action != "save" {
				return errMissing
			}
			e.ID, e.Author, e.Created, e.Updated = d.id(), u.ID, now, now
			e.Slug = uniqueSlug(d, e)
			d.Entries = append(d.Entries, e)
			return nil
		}
		index := slices.IndexFunc(d.Entries, func(candidate entry) bool { return candidate.ID == e.ID })
		if index < 0 || !canEdit(u, d.Entries[index]) {
			return errMissing
		}
		old := d.Entries[index]
		if r.FormValue("version") != old.Updated.Format(time.RFC3339Nano) {
			return formError("This item changed after you opened it. Reload it before saving.")
		}
		switch action {
		case "save":
			if old.Status == "trash" {
				return formError("Restore this item before editing it.")
			}
		case "trash":
			if old.Status == "trash" {
				return formError("This item is already in the trash.")
			}
			e.PreviousStatus, e.Status = old.Status, "trash"
		case "untrash":
			if old.Status != "trash" {
				return formError("Only trashed items can be restored.")
			}
			e.Status, e.PreviousStatus = old.PreviousStatus, ""
		case "revision":
			revision := positiveID(r.FormValue("revision"))
			history := d.Revisions[e.ID]
			if old.Status == "trash" || revision < 1 || revision > len(history) {
				return errMissing
			}
			saved := history[len(history)-revision]
			e.Title, e.Slug, e.Body, e.Excerpt = saved.Title, saved.Slug, saved.Body, saved.Excerpt
			e.Categories, e.Tags, e.Menu, e.Comments = saved.Categories, saved.Tags, saved.Menu, saved.Comments
			d.ensureCategories(e.Categories)
			e.FeaturedMedia, e.FeaturedAlt = saved.FeaturedMedia, saved.FeaturedAlt
			if !slices.ContainsFunc(d.Media, func(m media) bool { return m.ID == e.FeaturedMedia }) {
				e.FeaturedMedia, e.FeaturedAlt = 0, ""
			}
		default:
			return formError("Unknown content action.")
		}
		history := append(d.Revisions[e.ID], old)
		if len(history) > 30 {
			history = history[len(history)-30:]
		}
		d.Revisions[e.ID] = history
		e.Slug, e.Updated = uniqueSlug(d, e), now
		d.Entries[index] = e
		return nil
	})
	if errors.Is(err, errMissing) {
		a.missing(w, r)
	} else if err != nil {
		a.report(w, r, v, err)
	} else {
		redirect(w, r, entryPath(e)+"?saved=1")
	}
}

func summary(e entry) string {
	if e.Excerpt != "" {
		return e.Excerpt
	}
	lines := strings.Split(e.Body, "\n")
	for i, line := range lines {
		if line == ":::gallery" || line == ":::" {
			lines[i] = ""
			continue
		}
		for _, prefix := range []string{"### ", "## ", "> ", "- "} {
			if content, found := strings.CutPrefix(line, prefix); found {
				line = content
				break
			}
		}
		lines[i] = inlineMarkup.ReplaceAllStringFunc(line, func(token string) string {
			switch {
			case strings.HasPrefix(token, "**"):
				return token[2 : len(token)-2]
			case token[0] == 96:
				return token[1 : len(token)-1]
			case token[0] == '!':
				return ""
			default:
				label, _, _ := strings.Cut(token[1:], "](")
				return label
			}
		})
	}
	plain := strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	runes := []rune(plain)
	if len(runes) > 175 {
		return strings.TrimSpace(string(runes[:175])) + "…"
	}
	return plain
}

var inlineMarkup = regexp.MustCompile("!?\\[[^\\]\\n]+\\]\\([^\\s)]+\\)|\\*\\*[^*\\n]+\\*\\*|`[^`\\n]+`")
var galleryImage = regexp.MustCompile(`^!\[[^\]\n]+\]\([^\s)]+\)$`)

func inline(text string) string {
	var b strings.Builder
	last := 0
	for _, span := range inlineMarkup.FindAllStringIndex(text, -1) {
		b.WriteString(template.HTMLEscapeString(text[last:span[0]]))
		token := text[span[0]:span[1]]
		switch {
		case strings.HasPrefix(token, "**"):
			fmt.Fprintf(&b, "<strong>%s</strong>", template.HTMLEscapeString(token[2:len(token)-2]))
		case token[0] == '`':
			fmt.Fprintf(&b, "<code>%s</code>", template.HTMLEscapeString(token[1:len(token)-1]))
		default:
			isImage := token[0] == '!'
			label, href, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(token, "!"), "["), "](")
			href = href[:len(href)-1]
			parsed, err := url.Parse(href)
			local := strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") && !strings.Contains(href, "\\")
			remote := err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil
			if (local || remote) && err == nil {
				label, href = template.HTMLEscapeString(label), template.HTMLEscapeString(href)
				if isImage {
					fmt.Fprintf(&b, "<img src=\"%s\" alt=\"%s\" loading=\"lazy\">", href, label)
				} else {
					fmt.Fprintf(&b, "<a href=\"%s\">%s</a>", href, label)
				}
			} else {
				b.WriteString(template.HTMLEscapeString(token))
			}
		}
		last = span[1]
	}
	b.WriteString(template.HTMLEscapeString(text[last:]))
	return b.String()
}

func renderBody(body string) template.HTML {
	var b strings.Builder
	var paragraph []string
	list := false
	flush := func() {
		if len(paragraph) > 0 {
			fmt.Fprintf(&b, "<p>%s</p>", strings.Join(paragraph, "<br>"))
			paragraph = nil
		}
		if list {
			b.WriteString("</ul>")
			list = false
		}
	}
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line == ":::gallery" {
			var images []string
			end := i + 1
			for ; end < len(lines) && galleryImage.MatchString(lines[end]); end++ {
				if markup := inline(lines[end]); strings.HasPrefix(markup, "<img ") {
					images = append(images, markup)
				}
			}
			if end < len(lines) && lines[end] == ":::" && len(images) > 0 {
				flush()
				b.WriteString(`<div class="post-gallery">` + strings.Join(images, "") + "</div>")
				i = end
				continue
			}
		}
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "## "):
			flush()
			fmt.Fprintf(&b, "<h2>%s</h2>", inline(line[3:]))
		case strings.HasPrefix(line, "### "):
			flush()
			fmt.Fprintf(&b, "<h3>%s</h3>", inline(line[4:]))
		case strings.HasPrefix(line, "> "):
			flush()
			fmt.Fprintf(&b, "<blockquote>%s</blockquote>", inline(line[2:]))
		case strings.HasPrefix(line, "- "):
			if !list {
				flush()
				b.WriteString("<ul>")
				list = true
			}
			fmt.Fprintf(&b, "<li>%s</li>", inline(line[2:]))
		default:
			if list {
				flush()
			}
			paragraph = append(paragraph, inline(line))
		}
	}
	flush()
	// All text and attributes come from inline, which escapes user data.
	return template.HTML(b.String())
}
