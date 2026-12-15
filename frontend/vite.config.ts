/*
Purpose: Configure frontend development and production bundling.
Used by: Vite, npm scripts and the desktop build.
Responsibilities: Enable React and Wails binding support and restrict the development server to loopback.
Important: Production assets are embedded in the app; do not add a shipped sidecar server.
*/
import { spawnSync } from "node:child_process";
import metadata from "./package.json" with { type: "json" };
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";

// Source archives without Git history use 000 unless the builder supplies a number.
const build =
  process.env.KUBESIFT_BUILD_NUMBER ?? (spawnSync("git", ["rev-list", "--count", "HEAD"], { encoding: "utf8" }).stdout?.trim() || "0");
if (!/^\d+$/.test(build)) throw new Error("KUBESIFT_BUILD_NUMBER must contain only digits");
export default defineConfig({
  define: {
    "import.meta.env.KUBESIFT_VERSION": JSON.stringify(`${metadata.version}.${build.padStart(3, "0")}`),
  },
  build: {
    license: { fileName: ".vite/frontend-licenses.json" },
    rollupOptions: { input: "index.html" },
    outDir: "../internal/desktop/assets/dist",
    emptyOutDir: true,
  },
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [react(), wails("./bindings")],
});
