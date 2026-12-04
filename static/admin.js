const sidebar = document.querySelector(".sidebar");
const menuToggle = sidebar?.querySelector(".menu-toggle");

if (menuToggle) {
  sidebar.dataset.menu = "closed";
  menuToggle.hidden = false;
  menuToggle.addEventListener("click", () => {
    const expand = menuToggle.getAttribute("aria-expanded") === "false";
    menuToggle.setAttribute("aria-expanded", String(expand));
    sidebar.dataset.menu = expand ? "open" : "closed";
  });
}
