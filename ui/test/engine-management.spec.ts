import { test, expect } from '@playwright/test';
import {
  readFileSync,
  rmSync,
  copyFileSync,
  mkdirSync,
  writeFileSync
} from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';

test('room and ISO families remain separate while choosing and enabling room versions', async ({
  page,
  request
}) => {
  await page.goto('/engines');
  const iso = page.getByRole('article', { name: 'iso', exact: true });
  const room = page.getByRole('article', { name: 'room', exact: true });
  await expect(iso.getByRole('combobox')).toBeEnabled();
  await expect(room.getByRole('combobox')).toBeEnabled();
  await expect(room.getByText('Room acoustics', { exact: true })).toBeVisible();
  const second = await room
    .locator('option')
    .filter({ hasText: /^7.8.9$/ })
    .getAttribute('value');
  expect(second).toContain('engine-room-2.0.0');
  expect(await iso.locator('option').allTextContents()).toEqual(
    expect.arrayContaining(['4.5.6', '7.8.9'])
  );
  await room.getByRole('combobox').selectOption(second!);
  const toggle = room.getByRole('switch', {
    name: 'Enable engine room',
    exact: true
  });
  await expect(toggle).not.toBeChecked();
  await toggle.click();
  await expect(toggle).toBeChecked();
  const list = await (
    await request.get('http://127.0.0.1:18343/v1/engines')
  ).json();
  expect(
    list.engines.find((e: { name: string }) => e.name === 'room')
  ).toMatchObject({ enabled: true, version: '7.8.9' });
  expect(
    list.engines.find((e: { name: string }) => e.name === 'mock')
  ).toMatchObject({ default: true });
  await toggle.click();
  await page.reload();
  await expect(room.getByRole('combobox')).toHaveValue(second!);
  await expect(toggle).not.toBeChecked();
  const screenshots = join(tmpdir(), 'acalc-room-service-ui');
  mkdirSync(screenshots, { recursive: true });
  await page.screenshot({
    path: join(screenshots, 'families.png'),
    fullPage: true
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth
    )
  ).toBe(true);
  await page.screenshot({
    path: join(screenshots, 'families-narrow.png'),
    fullPage: true
  });
});

test('detected versions save immediately, rollback errors, and persist enablement on restart', async ({
  page,
  request
}) => {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto('/engines');
  let row = page.getByRole('article', { name: 'iso', exact: true });
  await expect(row.getByRole('combobox')).toBeEnabled();
  const first = await row
    .locator('option')
    .filter({ hasText: /^4.5.6$/ })
    .getAttribute('value');
  const second = await row
    .locator('option')
    .filter({ hasText: /^7.8.9$/ })
    .getAttribute('value');
  expect(first).toBeTruthy();
  expect(second).toBeTruthy();
  const secondBinary = readFileSync(second!);
  rmSync(second!);
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(row.getByRole('combobox')).toHaveCount(0);
  await expect(row.getByText('4.5.6', { exact: true })).toBeVisible();
  const toggle = row.getByRole('switch', {
    name: 'Enable engine iso',
    exact: true
  });
  await expect(toggle).toBeEnabled();
  await expect(toggle).not.toBeChecked();
  // One detected version can be enabled directly, without selecting or adding.
  await toggle.click();
  await expect(toggle).toBeChecked();
  await toggle.click();
  await expect(toggle).not.toBeChecked();
  writeFileSync(second!, secondBinary, { mode: 0o700 });
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(row.getByRole('combobox')).toHaveValue(first!);
  await expect(page.getByRole('button', { name: 'Save version' })).toHaveCount(
    0
  );
  await toggle.click();
  await request.get('http://127.0.0.1:18343/v1/engines');
  await request.post('http://127.0.0.1:18343/v1/engines/iso/calculations', {
    data: { values: [1, 2, 3], delay_ms: 15000 }
  });
  await page.waitForTimeout(1200);
  page.once('dialog', async (dialog) => {
    expect(dialog.message()).toContain('Switch version');
    await dialog.dismiss();
  });
  await row.getByRole('combobox').selectOption(second!);
  await expect(row.getByRole('combobox')).toHaveValue(first!);
  page.once('dialog', async (dialog) => {
    expect(dialog.message()).toContain('Switch version');
    await dialog.accept();
  });
  await row.getByRole('combobox').selectOption(second!);
  await expect(row.getByRole('combobox')).toHaveValue(second!);
  await expect
    .poll(
      async () =>
        (
          await (await request.get('http://127.0.0.1:18343/v1/engines')).json()
        ).engines.find((e: { name: string }) => e.name === 'iso').version
    )
    .toBe('7.8.9');
  await page.route('**/ui/actions/engines/select', (route) =>
    route.fulfill({
      status: 400,
      contentType: 'application/json',
      body: JSON.stringify({ notice: 'Version change failed.' })
    })
  );
  await row.getByRole('combobox').selectOption(first!);
  await expect(page.getByRole('alert')).toHaveText('Version change failed.');
  await expect(row.getByRole('combobox')).toHaveValue(second!);
  await page.unroute('**/ui/actions/engines/select');
  await toggle.click();
  await expect(toggle).not.toBeChecked();
  const control = JSON.parse(
    readFileSync(join(tmpdir(), 'acalc-ui-test-control-18342.json'), 'utf8')
  );
  process.kill(control.pid, 'SIGUSR2');
  await expect
    .poll(async () => {
      try {
        return (await request.get('http://127.0.0.1:18343/v1/engines')).json();
      } catch {
        return {};
      }
    })
    .toMatchObject({
      engines: expect.arrayContaining([
        expect.objectContaining({
          name: 'iso',
          enabled: false,
          state: 'disabled',
          version: null
        })
      ])
    });
  await page.reload();
  row = page.getByRole('article', { name: 'iso', exact: true });
  await expect(row.getByRole('combobox')).toHaveValue(second!);
  await expect(toggle).not.toBeChecked();
  rmSync(second!);
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(row.getByText(/no such file|unavailable/).last()).toBeVisible();
  await row.getByRole('combobox').selectOption(first!);
  await expect(row.getByRole('combobox')).toHaveCount(0);
  await expect(row.getByText('4.5.6', { exact: true })).toBeVisible();
  await expect(row.locator('p[role=status]')).toHaveCount(0);
  copyFileSync(first!, second!);
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(row.getByRole('combobox')).toHaveValue(first!);
  await expect(toggle).not.toBeChecked();
  await page.setViewportSize({ width: 1100, height: 860 });
  mkdirSync('/tmp/acalc-simple-local-ui', { recursive: true });
  await page.screenshot({
    path: '/tmp/acalc-simple-local-ui/engines.png',
    fullPage: true
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth
    )
  ).toBe(true);
  await page.screenshot({
    path: '/tmp/acalc-simple-local-ui/engines-narrow.png',
    fullPage: true
  });
  expect(errors).toEqual([]);
});
