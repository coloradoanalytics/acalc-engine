import { defineConfig } from '@playwright/test';
export default defineConfig({
  testDir: './test',
  workers: 1,
  use: { baseURL: 'http://127.0.0.1:18342', trace: 'retain-on-failure' },
  webServer: {
    command: 'node test/server.mjs',
    url: 'http://127.0.0.1:18342/ui/session',
    reuseExistingServer: false
  }
});
