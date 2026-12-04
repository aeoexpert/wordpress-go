package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
)

type category struct {
	ID, Parent              int
	Name, Slug, Description string
}

type categoryOption struct {
	category
	Label    string
	Selected bool
}

func (d database) categoryByName(name string) (category, bool) {
	for _, c := range d.Categories {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return category{}, false
}

func (d database) categoryByID(id int) (category, bool) {
	for _, c := range d.Categories {
		if c.ID == id {
			return c, true
		}
	}
	return category{}, false
}

func (d *database) ensureCategories(names []string) {
	for _, name := range names {
		if _, found := d.categoryByName(name); found {
			continue
		}
		base := slugify(name)
		if base == "" {
			continue
		}
		id := d.id()
		slug := base
		for slices.ContainsFunc(d.Categories, func(c category) bool { return c.Slug == slug }) {
			slug += "-category"
		}
		d.Categories = append(d.Categories, category{ID: id, Name: name, Slug: slug})
	}
}

func (d database) categoryOptions(selected []string) []categoryOption {
	children := make(map[int][]category)
	for _, c := range d.Categories {
		children[c.Parent] = append(children[c.Parent], c)
	}
	for _, group := range children {
		sort.Slice(group, func(i, j int) bool { return strings.ToLower(group[i].Name) < strings.ToLower(group[j].Name) })
	}
	var result []categoryOption
	var visit func(int, int)
	visit = func(parent, depth int) {
		for _, c := range children[parent] {
			checked := slices.ContainsFunc(selected, func(name string) bool { return strings.EqualFold(name, c.Name) })
			result = append(result, categoryOption{category: c, Label: strings.Repeat("— ", depth) + c.Name, Selected: checked})
			visit(c.ID, depth+1)
		}
	}
	visit(0, 0)
	return result
}

func (d database) insideCategory(name string, root int) bool {
	for c, found := d.categoryByName(name); found; c, found = d.categoryByID(c.Parent) {
		if c.ID == root {
			return true
		}
	}
	return false
}

func assignCategories(d database, r *http.Request) ([]string, error) {
	var names []string
	for _, value := range r.PostForm["category_id"] {
		c, ok := d.categoryByID(positiveID(value))
		if !ok {
			return names, formError("A selected category is unavailable. Select it again.")
		}
		if !slices.Contains(names, c.Name) {
			names = append(names, c.Name)
		}
	}
	return names, nil
}

func (a *app) changeCategory(u account, input category) (category, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	input.Slug = slugify(input.Slug)
	if input.Slug == "" {
		input.Slug = slugify(input.Name)
	}
	if input.Slug == "" || len(input.Name) > 100 || len(input.Description) > 1000 {
		return input, formError("Enter a category name with at least one letter or number.")
	}
	err := a.store.update(func(d *database) error {
		current, ok := d.user(u.ID)
		if !ok || (current.Role != "admin" && current.Role != "editor") {
			return errMissing
		}
		for _, c := range d.Categories {
			if c.ID != input.ID && (strings.EqualFold(c.Name, input.Name) || c.Slug == input.Slug) {
				return formError("That category name or URL slug is already in use.")
			}
		}
		for parent := input.Parent; parent != 0; {
			p, found := d.categoryByID(parent)
			if !found || p.ID == input.ID {
				return formError("Choose a parent outside this category’s own branch.")
			}
			parent = p.Parent
		}
		if input.ID == 0 {
			input.ID = d.id()
			d.Categories = append(d.Categories, input)
			return nil
		}
		index := slices.IndexFunc(d.Categories, func(c category) bool { return c.ID == input.ID })
		if index < 0 {
			return errMissing
		}
		old := d.Categories[index]
		rename := func(e *entry) {
			for i, name := range e.Categories {
				if strings.EqualFold(name, old.Name) {
					e.Categories[i] = input.Name
				}
			}
		}
		for i := range d.Entries {
			rename(&d.Entries[i])
			for j := range d.Revisions[d.Entries[i].ID] {
				rename(&d.Revisions[d.Entries[i].ID][j])
			}
		}
		d.Categories[index] = input
		return nil
	})
	return input, err
}

func categoryInput(r *http.Request) category {
	return category{
		ID: positiveID(r.FormValue("id")), Parent: positiveID(r.FormValue("parent")),
		Name: r.FormValue("name"), Slug: r.FormValue("slug"), Description: r.FormValue("description"),
	}
}

func (a *app) categories(w http.ResponseWriter, r *http.Request, u account) {
	if u.Role == "author" {
		a.missing(w, r)
		return
	}
	v := view{Page: "admin-categories", Section: "categories", Title: "Categories", User: u}
	if r.Method == http.MethodPost {
		if r.Header.Get("Accept") == "application/json" {
			input := categoryInput(r)
			input.ID = 0
			created, err := a.changeCategory(u, input)
			if err != nil {
				jsonFailure(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, created)
			return
		}
		input, err := a.changeCategory(u, categoryInput(r))
		if errors.Is(err, errMissing) {
			a.missing(w, r)
		} else if err != nil {
			v.CategoryForm = input
			a.report(w, r, v, err)
		} else {
			redirect(w, r, "/admin/categories?saved=1")
		}
		return
	}
	if id := positiveID(r.URL.Query().Get("edit")); id != 0 {
		var found bool
		v.CategoryForm, found = a.store.read().categoryByID(id)
		if !found {
			a.missing(w, r)
			return
		}
	}
	if r.URL.Query().Get("saved") == "1" {
		v.Notice = "Category saved."
	}
	a.render(w, r, http.StatusOK, v)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func jsonFailure(w http.ResponseWriter, err error) {
	var validation formError
	status, message := http.StatusInternalServerError, "The operation could not be completed."
	if errors.As(err, &validation) {
		status, message = http.StatusBadRequest, validation.Error()
	} else if errors.Is(err, errMissing) {
		status, message = http.StatusNotFound, "The requested item is unavailable."
	} else {
		log.Print(err)
	}
	writeJSON(w, status, map[string]string{"error": message})
}
