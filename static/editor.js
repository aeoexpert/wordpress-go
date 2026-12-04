const form = document.querySelector("#content-editor");
const source = form.elements.namedItem("body");
const status = form.elements.namedItem("status");
const stage = form.querySelector(".block-list");
const visual = form.querySelector(".visual-editor");
const sourcePanel = form.querySelector(".source-editor");
const footer = document.querySelector(".block-footer");
const inserter = document.querySelector("#block-inserter");
const inspector = document.querySelector("#document-inspector");
const narrow = window.matchMedia("(max-width: 700px)");
const search = inserter.querySelector(".block-search");
const pickerButtons = [...inserter.querySelectorAll("[data-add]")];
const inserterToggles = [...document.querySelectorAll("[data-open-inserter]")];
const settings = document.querySelector("[data-settings]");
const publish = document.querySelector("[data-save]");
const draft = document.querySelector("[data-draft]");
const markdown = footer.querySelector("[data-source]");
const wordCount = footer.querySelector(".word-count");
const csrf = form.elements.namedItem("csrf").value;
const mediaPicker = new MediaPicker(document.querySelector(".media-dialog"), document.querySelector("#block-media").content.querySelectorAll("option"), csrf);
const featuredID = form.elements.namedItem("featured_media");
const featuredAlt = form.elements.namedItem("featured_alt");
const featuredPreview = form.querySelector("[data-featured-preview]");
const featuredChoose = form.querySelector("[data-featured-choose]");
const featuredRemove = form.querySelector("[data-featured-remove]");
const blocks = new WeakMap();
const labels = { paragraph: "Paragraph", heading: "Heading", list: "List", quote: "Quote", image: "Image", gallery: "Gallery" };
let insertAfter = null;
let returnFocus = null;

function setSettings(open) {
  if (open && narrow.matches) setInserter(false);
  inspector.hidden = !open;
  settings.setAttribute("aria-expanded", String(open));
}

function filterBlocks() {
  const query = search.value.trim().toLowerCase();
  for (const button of pickerButtons) {
    button.hidden = !labels[button.dataset.add].toLowerCase().includes(query);
  }
  inserter.querySelector(".no-block-matches").hidden = pickerButtons.some((button) => !button.hidden);
}

function setInserter(open, trigger) {
  inserter.hidden = !open;
  for (const toggle of inserterToggles) toggle.setAttribute("aria-expanded", String(open));
  if (open) {
    if (narrow.matches) setSettings(false);
    returnFocus = trigger;
    insertAfter = trigger.closest(".block-appender") ? null : stage.querySelector(".block-item:focus-within");
    search.value = "";
    filterBlocks();
    search.focus();
  } else if (trigger) {
    returnFocus?.focus();
  }
}

function updateWordCount() {
  const text = source.value.replace(/\]\([^\n)]+\)/g, "]");
  const count = (text.match(/[\p{L}\p{N}]+(?:['’][\p{L}\p{N}]+)*/gu) ?? []).length;
  wordCount.textContent = `${count.toLocaleString()} ${count === 1 ? "word" : "words"}`;
}

function updateActions() {
  const labels = {
    draft: "Publish",
    published: form.dataset.published === "true" ? "Update" : "Publish",
    scheduled: "Schedule",
  };
  publish.textContent = labels[status.value];
  draft.hidden = status.value !== "draft";
}

function parseBlock(raw) {
  if (raw.startsWith(":::gallery\n") && raw.endsWith("\n:::")) {
    const images = raw.split("\n").slice(1, -1).map(parseBlock);
    if (images.length && images.every((image) => image.type === "image")) return {type: "gallery", images, raw};
  }
  const image = raw.match(/^!\[([^\]\n]+)\]\(([^\s)]+)\)$/);
  if (image) return { type: "image", url: image[2], alt: image[1], raw };
  if (/^#{2,3} [^\n]*$/.test(raw)) {
    const [prefix, ...words] = raw.split(" ");
    return { type: "heading", prefix: prefix + " ", text: words.join(" "), raw };
  }
  for (const [prefix, type] of [["- ", "list"], ["> ", "quote"]]) {
    const lines = raw.split("\n");
    if (lines.every((line) => line.startsWith(prefix))) {
      return { type, prefix, text: lines.map((line) => line.slice(prefix.length)).join("\n"), raw };
    }
  }
  return { type: "paragraph", text: raw, raw };
}

function imageURL(value) {
  if (/^\/(?!\/)[^\\\s]*$/.test(value)) return value;
  try {
    const url = new URL(value);
    if (url.protocol === "https:" && !url.username && !url.password) return url.href;
  } catch {
    return "";
  }
  return "";
}

function serialize(block) {
  if (block.raw !== undefined) return block.raw;
  if (block.type === "image") return imageMarkdown(block);
  if (block.type === "gallery") {
    const images = block.images.map(imageMarkdown).filter(Boolean);
    return images.length ? `:::gallery\n${images.join("\n")}\n:::` : "";
  }
  if (!block.text.trim()) return "";
  return block.prefix
    ? block.text.split("\n").filter((line) => line.trim()).map((line) => block.prefix + line).join("\n")
    : block.text;
}

function imageMarkdown(image) {
  const url = imageURL(image.url?.trim()).replaceAll(")", "%29");
  const alt = (image.alt || "Image").replace(/[\]\r\n]/g, "").trim() || "Image";
  return url ? `![${alt}](${url})` : "";
}

function setFeatured(image) {
  featuredID.value = image?.id ?? 0;
  featuredAlt.value = "";
  featuredPreview.alt = "";
  if (image) featuredPreview.src = image.url;
  else featuredPreview.removeAttribute("src");
  featuredPreview.hidden = !image;
  featuredRemove.hidden = !image;
  featuredAlt.closest("label").hidden = !image;
  featuredChoose.textContent = image ? "Replace image" : "Set featured image";
}

function syncSource() {
  source.value = [...stage.children].map((item) => serialize(blocks.get(item))).filter(Boolean).join("\n\n");
  updateWordCount();
}

function field(tag, name, placeholder, value = "") {
  const element = document.createElement(tag);
  element.setAttribute("aria-label", name);
  element.placeholder = placeholder;
  element.value = value;
  return element;
}

function labeled(name, input) {
  const label = document.createElement("label");
  label.append(name, input);
  return label;
}

function action(text, title, callback) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "editor-action";
  button.textContent = text;
  button.title = title;
  button.setAttribute("aria-label", title);
  button.addEventListener("click", callback);
  return button;
}

function imageFields(item, block, change) {
  const fields = document.createElement("div");
  fields.className = "image-fields";
  const preview = document.createElement("img");
  preview.alt = "";
  preview.loading = "lazy";
  const url = field("input", "Image URL", "/media/image.png or https://…", block.url);
  const alt = field("input", "Alternative text", "Describe the image", block.alt);

  function updatePreview() {
    const address = imageURL(url.value.trim());
    preview.hidden = !address;
    if (address) preview.src = address;
    else preview.removeAttribute("src");
  }

  const library = action("Media Library", "Choose an image from the Media Library", () => {
    const current = mediaPicker.items.find((image) => image.url === url.value);
    mediaPicker.open({title: "Select image", action: "Select image", selected: current ? [current.id] : [], apply: ([image]) => {
      url.value = image.url;
      change("url", url.value);
      updatePreview();
    }});
  });
  url.addEventListener("input", () => change("url", url.value));
  url.addEventListener("change", updatePreview);
  alt.addEventListener("input", () => change("alt", alt.value));
  updatePreview();
  fields.append(preview, library, labeled("Image URL", url), labeled("Alternative text", alt));
  item.append(fields);
}

function galleryFields(item, block, change) {
  const fields = document.createElement("div");
  fields.className = "image-fields gallery-fields";
  const grid = document.createElement("div");
  grid.className = "editor-gallery";
  const choose = action("Add images", "Select gallery images", () => {
    const current = block.images.map((image) => mediaPicker.items.find((entry) => entry.url === image.url)?.id).filter(Boolean);
    mediaPicker.open({title: "Gallery images", action: "Update gallery", multiple: true, selected: current, apply: (chosen) => {
      const currentURLs = new Set(mediaPicker.items.map((entry) => entry.url));
      const external = block.images.filter((image) => !currentURLs.has(image.url));
      const selected = chosen.map((entry) => block.images.find((image) => image.url === entry.url) ?? {url: entry.url, alt: ""});
      change("images", [...selected, ...external]);
      renderGallery();
    }});
  });
  function renderGallery() {
    grid.replaceChildren();
    for (const [index, image] of block.images.entries()) {
      const tile = document.createElement("div");
      tile.className = "gallery-tile";
      const preview = document.createElement("img");
      preview.alt = "";
      const address = imageURL(image.url);
      if (address) preview.src = address;
      else preview.hidden = true;
      const alt = field("input", "Alternative text", "Alternative text", image.alt);
      alt.addEventListener("input", () => {
        image.alt = alt.value;
        change("images", block.images);
      });
      const controls = document.createElement("div");
      controls.className = "gallery-tile-actions";
      function move(offset) {
        const position = index + offset;
        if (position < 0 || position >= block.images.length) return;
        const images = [...block.images];
        [images[index], images[position]] = [images[position], images[index]];
        change("images", images);
        renderGallery();
        grid.children[position].querySelector("input").focus();
      }
      controls.append(action("←", "Move image earlier", () => move(-1)), action("→", "Move image later", () => move(1)), action("×", "Remove image", () => {
        change("images", block.images.filter((_, position) => position !== index));
        renderGallery();
        choose.focus();
      }));
      tile.append(preview, alt, controls);
      grid.append(tile);
    }
    choose.textContent = block.images.length ? "Edit gallery" : "Add images";
  }
  fields.append(grid, choose);
  item.append(fields);
  renderGallery();
}

function resize(textarea) {
  textarea.rows = 1;
  textarea.style.height = "auto";
  textarea.style.height = textarea.scrollHeight + "px";
}

function addBlock(block, after = null, focus = false) {
  const item = document.createElement("section");
  item.className = "block-item";
  item.dataset.block = block.type;
  item.setAttribute("aria-label", labels[block.type] + " block");
  blocks.set(item, block);
  const tools = document.createElement("div");
  tools.className = "block-tools";
  tools.setAttribute("role", "group");
  tools.setAttribute("aria-label", "Block actions");
  const type = document.createElement("span");
  type.className = "block-type";
  type.textContent = labels[block.type];

  function change(key, value) {
    block[key] = value;
    delete block.raw;
    syncSource();
  }

  function move(direction) {
    const sibling = direction < 0 ? item.previousElementSibling : item.nextElementSibling;
    if (!sibling) return;
    if (direction < 0) sibling.before(item);
    else sibling.after(item);
    syncSource();
    item.querySelector("textarea, input, select")?.focus();
  }

  const remove = action("×", "Remove block", () => {
    const neighbor = item.nextElementSibling ?? item.previousElementSibling;
    item.remove();
    if (!stage.children.length) addBlock({type: "paragraph", text: ""}, null, true);
    else neighbor.querySelector("textarea, input, select")?.focus();
    syncSource();
  });
  tools.append(type, action("↑", "Move block up", () => move(-1)), action("↓", "Move block down", () => move(1)), remove);
  item.append(tools);

  if (block.type === "image") {
    imageFields(item, block, change);
  } else if (block.type === "gallery") {
    galleryFields(item, block, change);
  } else {
    const hints = { paragraph: "Type / to choose a block", heading: "Write heading…", list: "One list item per line", quote: "Write quote…" };
    const text = field("textarea", labels[block.type], hints[block.type], block.text);
    text.rows = 1;
    text.addEventListener("input", () => {
      change("text", text.value);
      resize(text);
    });

    if (block.type === "paragraph") {
      tools.insertBefore(action("B", "Bold", () => {
        const { selectionStart, selectionEnd } = text;
        const selected = text.value.slice(selectionStart, selectionEnd) || "bold text";
        text.setRangeText(`**${selected}**`, selectionStart, selectionEnd, "select");
        text.setSelectionRange(selectionStart + 2, selectionStart + 2 + selected.length);
        text.focus();
        change("text", text.value);
        resize(text);
      }), remove);
      tools.insertBefore(action("Link", "Insert link", () => {
        const { selectionStart, selectionEnd } = text;
        const selected = text.value.slice(selectionStart, selectionEnd) || "Link text";
        const address = "https://example.com";
        const prefix = `[${selected}](`;
        text.setRangeText(`${prefix}${address})`, selectionStart, selectionEnd);
        const addressStart = selectionStart + prefix.length;
        text.setSelectionRange(addressStart, addressStart + address.length);
        text.focus();
        change("text", text.value);
        resize(text);
      }), remove);
    }

    text.addEventListener("keydown", (event) => {
      const isText = block.type === "paragraph" || block.type === "heading";
      if (event.isComposing || !isText) return;
      if (event.key === "/" && !text.value && block.type === "paragraph") {
        event.preventDefault();
        setInserter(true, text);
        insertAfter = item;
      }
      if (event.key !== "Enter" || event.shiftKey) return;
      event.preventDefault();
      const rest = text.value.slice(text.selectionEnd);
      text.value = text.value.slice(0, text.selectionStart);
      change("text", text.value);
      resize(text);
      addBlock({ type: "paragraph", text: rest }, item, true);
      syncSource();
    });
    item.append(text);
  }

  if (after) after.after(item);
  else stage.append(item);
  const text = item.querySelector("textarea");
  if (text && !visual.hidden) resize(text);
  if (focus) item.querySelector("textarea, input, .image-fields button")?.focus();
}

function loadBlocks() {
  stage.replaceChildren();
  const parts = source.value.trimEnd().split(/\n[ \t]*\n(?:[ \t]*\n)*/);
  for (const raw of parts) addBlock(parseBlock(raw));
}

function setMode(useSource) {
  markdown.setAttribute("aria-pressed", String(useSource));
  markdown.textContent = useSource ? "Visual editor" : "Edit Markdown";
  sourcePanel.hidden = !useSource;
  visual.hidden = useSource;
  for (const button of inserterToggles) button.hidden = useSource;
  if (useSource) {
    setInserter(false);
    source.focus();
  } else {
    loadBlocks();
  }
}

for (const toggle of inserterToggles) {
  toggle.addEventListener("pointerdown", (event) => {
    if (stage.contains(document.activeElement)) event.preventDefault();
  });
  toggle.addEventListener("click", () => setInserter(inserter.hidden, toggle));
}
inserter.querySelector("[data-close-inserter]").addEventListener("click", () => setInserter(false, true));
search.addEventListener("input", filterBlocks);
for (const button of pickerButtons) {
  button.addEventListener("click", () => {
    const type = button.dataset.add;
    const replacement = {type, text: "", images: [], prefix: {heading: "## ", list: "- ", quote: "> "}[type]};
    const anchor = insertAfter || (stage.children.length === 1 ? stage.firstElementChild : null);
    const empty = anchor && !serialize(blocks.get(anchor)).trim();
    addBlock(replacement, anchor, true);
    if (empty) anchor.remove();
    setInserter(false);
  });
}
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && !inserter.hidden) setInserter(false, true);
});
settings.addEventListener("click", () => setSettings(inspector.hidden));
inspector.querySelector("[data-close-settings]").addEventListener("click", () => {
  setSettings(false);
  settings.focus();
});
markdown.addEventListener("click", () => setMode(sourcePanel.hidden));
source.addEventListener("input", updateWordCount);
status.addEventListener("change", updateActions);
featuredChoose.addEventListener("click", () => {
  mediaPicker.open({title: "Featured image", action: "Set featured image", selected: [Number(featuredID.value)], apply: ([image]) => {
    if (Number(featuredID.value) !== image.id) setFeatured(image);
  }});
});
featuredRemove.addEventListener("click", () => setFeatured(null));
featuredAlt.addEventListener("input", () => { featuredPreview.alt = featuredAlt.value; });

const createCategory = form.querySelector("[data-create-category]");
if (createCategory) {
  const name = form.querySelector("[data-category-name]");
  const parent = form.querySelector("[data-category-parent]");
  const checks = form.querySelector(".category-checks");
  const error = form.querySelector("[data-category-error]");
  createCategory.addEventListener("click", async () => {
    error.hidden = true;
    createCategory.disabled = true;
    try {
      const data = new URLSearchParams({csrf, name: name.value, parent: parent.value});
      const category = await postEditorForm("/admin/categories", data);
      const prefix = category.Parent ? "— ".repeat(1 + (parent.selectedOptions[0].textContent.match(/— /g) ?? []).length) : "";
      const label = document.createElement("label");
      label.className = "check";
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.name = "category_id";
      checkbox.value = category.ID;
      checkbox.checked = true;
      label.append(checkbox, prefix + category.Name);
      checks.querySelector("[data-category-empty]")?.remove();
      checks.append(label);
      parent.add(new Option(prefix + category.Name, category.ID));
      parent.value = "0";
      name.value = "";
      name.closest("details").open = false;
      checkbox.focus();
    } catch (failure) {
      error.textContent = failure.message;
      error.hidden = false;
    } finally {
      createCategory.disabled = false;
    }
  });
  name.addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      event.preventDefault();
      createCategory.click();
    }
  });
}
form.addEventListener("submit", (event) => {
  if (event.submitter === publish && status.value === "draft") status.value = "published";
  if (event.submitter === draft) status.value = "draft";
});
window.addEventListener("resize", () => {
  if (!visual.hidden) stage.querySelectorAll("textarea").forEach(resize);
});
settings.hidden = false;
inspector.querySelector("[data-close-settings]").hidden = false;
footer.hidden = false;
setSettings(!narrow.matches);
setMode(false);
updateActions();
updateWordCount();
