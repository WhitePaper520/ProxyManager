import { defineConfig } from "vite";
import { gzipSync } from "node:zlib";
import vue from "@vitejs/plugin-vue";
export default defineConfig({
  plugins: [
    vue(),
    {
      name: "precompress-assets",
      enforce: "post",
      generateBundle(_, bundle) {
        for (const asset of Object.values(bundle)) {
          if (!/\.(js|css)$/.test(asset.fileName)) continue;
          this.emitFile({
            type: "asset",
            fileName: asset.fileName + ".gz",
            source: gzipSync(
              asset.type === "chunk" ? asset.code : asset.source,
            ),
          });
        }
      },
    },
  ],
  build: { outDir: "../Backend/wwwroot", emptyOutDir: true },
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    cors: false,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:17980",
        changeOrigin: true,
        configure(proxy) {
          proxy.on("proxyReq", (out, req) => {
            if (req.headers.origin === "http://127.0.0.1:5173")
              out.setHeader("Origin", "http://127.0.0.1:17980");
          });
        },
      },
    },
  },
});

