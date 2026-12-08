import { writeFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";
import { defineConfig, type Plugin } from "vite";

// Vite empties dist/ on every build, which deletes the tracked placeholder that
// keeps `//go:embed all:frontend/dist` compiling on a fresh clone (go vet and
// go test compile main.go without building the frontend first). Put it back.
function keepDistPlaceholder(): Plugin {
  return {
    name: "greenlight:keep-dist-placeholder",
    apply: "build",
    closeBundle() {
      writeFileSync(new URL("./dist/gitkeep", import.meta.url), "");
    },
  };
}

export default defineConfig({
  // `wails3 dev` starts this server through the Taskfile and proxies the app
  // window to it; the port comes from the Taskfile's VITE_PORT.
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [
    // The router plugin must run before the React plugin.
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    tailwindcss(),
    // Typed custom events from the generated bindings (frontend/bindings).
    wails("./bindings"),
    keepDistPlaceholder(),
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
});
