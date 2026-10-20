import { defineConfig } from 'vite';
import { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [
    tailwindcss(),
    sveltekit({
      adapter: adapter({ fallback: 'index.html' }),
      paths: { relative: false }
    })
  ],
  resolve: { dedupe: ['svelte'] },
  server: { proxy: { '/ui': 'http://127.0.0.1:8342' } }
});
