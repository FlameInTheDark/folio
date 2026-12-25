import path from "path";
import { fileURLToPath } from "url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { viteSingleFile } from "vite-plugin-singlefile";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const proxyTarget = process.env.VITE_PROXY_TARGET ?? "http://localhost:3000";

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    react({
      babel: {
        plugins: ['babel-plugin-react-compiler'],
      },
    }),
    tailwindcss(),
    viteSingleFile(),
  ],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "src"),
    },
  },
  server: {
    proxy: {
      "/self-service": { target: proxyTarget, changeOrigin: true },
      "/sessions": { target: proxyTarget, changeOrigin: true },
      "/.well-known/ory": { target: proxyTarget, changeOrigin: true },
      "/.well-known/caldav": { target: proxyTarget, changeOrigin: true },
      "/caldav": { target: proxyTarget, changeOrigin: true },
      "/api": { target: proxyTarget, changeOrigin: true },
    },
  },
});
