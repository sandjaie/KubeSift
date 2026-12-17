/*
Purpose: Keep typed values literal across KubeSift.
Used by: The product and developer validation entry points.
Responsibilities: Disable WebView typing assistance for each text field before input.
Important: Preserve application suggestions, keyboard events and composition.
*/
// Capture focus before field handlers run, including autofocus in newly opened dialogs.
document.addEventListener(
  "focus",
  (event) => {
    const field = event.target;
    if (!(field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement)) return;
    if (field.type === "checkbox" || field.type === "radio") return;
    field.setAttribute("autocorrect", "off");
    field.setAttribute("autocapitalize", "none");
    field.setAttribute("autocomplete", "off");
    field.setAttribute("spellcheck", "false");
  },
  true,
);
