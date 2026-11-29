import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import wails from "@wailsio/runtime/plugins/vite"
import { defineConfig } from "vite"

// The desktop app (cmd/nichegraph) serves this build from its own binary (web/embed.go). In development `wails3 dev`
// runs Vite on WAILS_VITE_PORT, as Wails' React template does (v3/internal/templates/react/frontend/vite.config.ts).
export default defineConfig({
  plugins: [react(), tailwindcss(), wails("./src/bindings")],
  resolve: {
    alias: {
      "@": resolve(import.meta.dirname, "./src"),
    },
  },
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  build: {
    // dist/.gitkeep is committed so that `go build` works before the first web build (hypomnema's web/vite.config.ts).
    emptyOutDir: false,
    // Every Phosphor icon is in the bundle, since the model names a type's icon at run time; the app loads it from its
    // own binary, so the size costs no download.
    chunkSizeWarningLimit: 8000,
  },
})
