import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  // This frontend needs no environment variables. Only the server receives credentials.
  envPrefix: [],
  envDir: false,
  plugins: [react()],
  server: {
    proxy: {
      "/api": "http://localhost:8080",
    },
  },
});
