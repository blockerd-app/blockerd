import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, loadEnv, lazyPlugins } from "vite-plus";
import react from "@vitejs/plugin-react";

const rootDir = path.dirname(fileURLToPath(import.meta.url));
const proEntry = path.resolve(rootDir, "src/pro/index.ts");
const proStub = path.resolve(rootDir, "src/pro-stub.ts");

// Dev: `make run` (backend on :8553) and `make dev-web`. Point the proxy elsewhere with
// BLOCKERD_API=http://127.0.0.1:8082 make dev-web
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", ""); // also picks up variables from the shell
  const hasPro = fs.existsSync(proEntry);
  const edition = (env.VITE_EDITION || (hasPro ? "pro" : "community")).toLowerCase();
  const usePro = hasPro && edition !== "community";

  const apiTarget = env.BLOCKERD_API || "http://localhost:8553";
  const apiOrigin = new URL(apiTarget).origin;

  return {
    fmt: {},
    lint: {
      jsPlugins: [{ name: "vite-plus", specifier: "vite-plus/oxlint-plugin" }],
      rules: { "vite-plus/prefer-vite-plus-imports": "error" },
      options: { typeAware: true, typeCheck: true },
    },
    plugins: lazyPlugins(() => [react()]),
    resolve: {
      alias: {
        "@pro-ext": usePro ? proEntry : proStub,
      },
    },
    server: {
      proxy: {
        "/api": {
          target: apiTarget,
          changeOrigin: true,
          secure: false,
          configure: (proxy) => {
            proxy.on("proxyReq", (proxyReq) => {
              if (proxyReq.getHeader("origin")) {
                proxyReq.setHeader("origin", apiOrigin);
              }
            });
          },
        },
      },
    },
    build: { outDir: "dist", emptyOutDir: true },
  };
});
