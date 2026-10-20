import { test, expect } from '@playwright/test';
import { mkdirSync } from 'node:fs';
const output = '/tmp/acalc-simple-local-ui';

test('switches preserve authoritative state through keyboard, pending and failed saves', async ({
  page
}) => {
  await page.goto('/engines');
  const row = page.getByRole('article', { name: 'mock', exact: true });
  const toggle = row.getByRole('switch', {
    name: 'Enable engine mock',
    exact: true
  });
  await expect(toggle).toBeEnabled();
  await expect(toggle).toBeChecked();
  let calls = 0;
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/ui/actions/engines/mock/disable', async (route) => {
    calls++;
    await pending;
    await route.fulfill({
      status: 400,
      contentType: 'application/json',
      body: JSON.stringify({ notice: 'Could not save enablement.' })
    });
  });
  await toggle.click();
  await expect(toggle).toBeDisabled();
  await expect(toggle).toBeChecked();
  await page.keyboard.press('Space');
  expect(calls).toBe(1);
  release();
  await expect(page.getByRole('alert')).toHaveText(
    'Could not save enablement.'
  );
  await expect(toggle).toBeEnabled();
  await expect(toggle).toBeChecked();
  await page.unroute('**/ui/actions/engines/mock/disable');
  await toggle.click();
  await expect(toggle).not.toBeChecked();
  await page.reload();
  await expect(toggle).toBeEnabled();
  await expect(toggle).not.toBeChecked();
  await toggle.focus();
  await page.keyboard.press('Space');
  await expect(toggle).toBeChecked();
  await toggle.focus();
  await page.keyboard.press('Enter');
  await expect(toggle).not.toBeChecked();
  await page.reload();
  await expect(toggle).toBeEnabled();
  await expect(toggle).not.toBeChecked();
  await toggle.click();
  await expect(toggle).toBeChecked();
});

test('disconnected state disables controls with a visible diagnosis', async ({
  page,
  request
}) => {
  const snapshot = await (await request.get('/ui/state')).json();
  await page.route('**/ui/events', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'text/event-stream',
      body: `event: state\ndata: ${JSON.stringify(snapshot)}\n\n`
    })
  );
  await page.goto('/engines');
  await expect(
    page.getByText('Connection lost. Reconnecting…', { exact: true })
  ).toBeVisible();
  await expect(
    page.getByRole('switch', { name: 'Enable engine mock', exact: true })
  ).toBeDisabled();
});

test('remaining screens are compact and usable on narrow viewports', async ({
  page,
  request
}) => {
  mkdirSync(output, { recursive: true });
  await request.get('http://127.0.0.1:18343/v1/engines');
  const accepted = await (
    await request.post('http://127.0.0.1:18343/v1/engines/mock/calculations', {
      data: { values: [1, 2, 3] }
    })
  ).json();
  for (const [name, path] of [
    ['overview', '/'],
    ['engines', '/engines'],
    ['requests', '/requests'],
    ['request', `/requests/${accepted.id}`]
  ]) {
    await page.setViewportSize({ width: 1100, height: 860 });
    await page.goto(path);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await page.screenshot({ path: `${output}/${name}.png`, fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth
      )
    ).toBe(true);
  }
});
