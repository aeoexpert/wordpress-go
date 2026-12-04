async function postEditorForm(url, data) {
  const response = await fetch(url, {method: "POST", headers: {Accept: "application/json"}, body: data});
  if (!response.headers.get("Content-Type")?.includes("application/json")) {
    throw new Error("The request could not be completed. Check your sign-in and try again.");
  }
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || "The request could not be completed.");
  return result;
}

class MediaPicker {
  constructor(dialog, options, csrf) {
    this.dialog = dialog;
    this.grid = dialog.querySelector(".media-dialog-grid");
    this.search = dialog.querySelector("[data-media-search]");
    this.upload = dialog.querySelector("[data-media-upload]");
    this.confirm = dialog.querySelector("[data-media-confirm]");
    this.error = dialog.querySelector("[data-media-error]");
    this.count = dialog.querySelector("[data-media-count]");
    this.csrf = csrf;
    this.items = [...options].map((option) => ({id: Number(option.dataset.id), name: option.textContent, url: option.value})).reverse();
    this.selected = new Set();
    this.search.addEventListener("input", () => this.render());
    this.upload.addEventListener("change", () => this.uploadFiles());
    this.confirm.addEventListener("click", () => {
      if (this.busy || !this.selected.size) return;
      const chosen = [...this.selected].map((id) => this.items.find((item) => item.id === id));
      const apply = this.apply;
      this.dialog.close();
      apply(chosen);
    });
    this.close = dialog.querySelector("[data-media-close]");
    this.close.addEventListener("click", () => dialog.close());
    dialog.addEventListener("cancel", (event) => {
      if (this.busy) event.preventDefault();
    });
  }

  open({title, action, multiple = false, selected = [], apply}) {
    this.apply = apply;
    this.multiple = multiple;
    this.selected = new Set(selected.filter((id) => this.items.some((item) => item.id === id)));
    this.dialog.querySelector("h2").textContent = title;
    this.confirm.textContent = action;
    this.error.hidden = true;
    this.search.value = "";
    this.render();
    this.dialog.showModal();
    this.search.focus();
  }

  render() {
    const query = this.search.value.trim().toLowerCase();
    this.grid.replaceChildren();
    for (const item of this.items) {
      if (!item.name.toLowerCase().includes(query)) continue;
      const tile = document.createElement("button");
      tile.type = "button";
      tile.className = "media-option";
      tile.dataset.mediaId = item.id;
      const thumbnail = document.createElement("img");
      thumbnail.src = item.url;
      thumbnail.alt = "";
      thumbnail.loading = "lazy";
      const name = document.createElement("span");
      name.textContent = item.name;
      tile.append(thumbnail, name);
      tile.addEventListener("click", () => {
        if (this.selected.has(item.id)) this.selected.delete(item.id);
        else {
          if (!this.multiple) this.selected.clear();
          this.selected.add(item.id);
        }
        this.updateSelection();
      });
      this.grid.append(tile);
    }
    if (!this.grid.children.length) {
      const empty = document.createElement("p");
      empty.className = "muted";
      empty.textContent = query ? "No images match your search." : "Upload an image to get started.";
      this.grid.append(empty);
    }
    this.updateSelection();
  }

  updateSelection() {
    for (const tile of this.grid.querySelectorAll("[data-media-id]")) {
      tile.setAttribute("aria-pressed", String(this.selected.has(Number(tile.dataset.mediaId))));
    }
    this.count.textContent = this.busy ? "Uploading…" : `${this.selected.size} selected`;
    this.confirm.disabled = this.busy || this.selected.size === 0;
    this.upload.disabled = this.busy;
    this.close.disabled = this.busy;
  }

  async uploadFiles() {
    const files = [...this.upload.files];
    if (!files.length) return;
    this.busy = true;
    this.error.hidden = true;
    this.updateSelection();
    const failures = [];
    for (const file of files) {
      const data = new FormData();
      data.set("csrf", this.csrf);
      data.set("file", file);
      try {
        const item = await postEditorForm("/admin/media/upload", data);
        this.items.unshift(item);
        if (!this.multiple) this.selected.clear();
        this.selected.add(item.id);
      } catch (error) {
        failures.push(`${file.name}: ${error.message}`);
      }
    }
    this.upload.value = "";
    this.search.value = "";
    this.busy = false;
    this.error.textContent = failures.join(" ");
    this.error.hidden = !failures.length;
    this.render();
  }
}
