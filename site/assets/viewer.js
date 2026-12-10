// Keep the direct image links available when a browser cannot open a modal dialog.
const viewer = document.querySelector(".viewer");
const canvas = viewer.querySelector(".viewer-image");
const photo = canvas.querySelector("img");
const zoom = document.querySelector("#viewer-zoom");
const closeButton = document.querySelector("#viewer-close");
let opener;

if (typeof viewer.showModal === "function") {
  for (const link of document.querySelectorAll(".screen")) {
    link.setAttribute("aria-haspopup", "dialog");
    link.addEventListener("click", (event) => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      opener = link;
      photo.src = link.href;
      photo.alt = link.querySelector("img").alt;
      document.querySelector("#viewer-title").textContent = link.closest("figure").querySelector("strong").textContent;
      viewer.showModal();
    });
  }
}
zoom.addEventListener("click", () => {
  const actualSize = canvas.classList.toggle("actual-size");
  zoom.setAttribute("aria-pressed", String(actualSize));
  canvas.scrollTo(0, 0);
});
closeButton.addEventListener("click", () => viewer.close());
viewer.addEventListener("click", (event) => {
  if (event.target === viewer) viewer.close();
});
viewer.addEventListener("close", () => {
  canvas.classList.remove("actual-size");
  zoom.setAttribute("aria-pressed", "false");
  canvas.scrollTo(0, 0);
  opener?.focus({ preventScroll: true });
});
