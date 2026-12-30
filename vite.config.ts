import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [svelte()],
  base: './',
  publicDir: false,
  build: {
    // web/embed.go が static を丸ごと埋め込むので、ここに出せば実行ファイルに入る
    outDir: 'web/static/dist',
    emptyOutDir: true,
    modulePreload: false,
    rolldownOptions: {
      input: { new: 'web/src/new.ts', watch: 'web/src/watch.ts' },
      // テンプレートに名前を直接書くので、ハッシュを付けない
      output: { entryFileNames: '[name].js', chunkFileNames: '[name].js', assetFileNames: '[name][extname]' },
    },
  },
  // 指定しないとテストでサーバー用の Svelte が使われ、mount が失敗する
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  test: { environment: 'jsdom', include: ['web/src/**/*.test.ts'] },
});
