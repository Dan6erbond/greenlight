import { writeFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// Vite empties dist/ on every build, which deletes the tracked placeholder that
// keeps `//go:embed all:frontend/dist` compiling on a fresh clone. Put it back.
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
  plugins: [
    // The router plugin must run before the React plugin.
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    tailwindcss(),
    keepDistPlaceholder(),
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
});
