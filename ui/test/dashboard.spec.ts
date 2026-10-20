import { test, expect } from '@playwright/test';

test('overview shows Connection Settings and calculations without extra pages', async ({
  page,
  request
}) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
  await expect(
    page.getByRole('heading', { name: 'Connection Settings', exact: true })
  ).toBeVisible();
  await expect(
    page.getByText('http://127.0.0.1:18343', { exact: true })
  ).toBeVisible();
  await expect(page.getByRole('navigation').getByRole('link')).toHaveText([
    'Overview',
    'Engines',
    'Calculations'
  ]);
  await expect(
    page.getByText(
      /QGIS|Default|Calculations at once|Retained calculations|Maximum request bytes/
    )
  ).toHaveCount(0);
  const response = await request.post(
    'http://127.0.0.1:18343/v1/engines/mock/calculations',
    { data: { values: [1, 2, 3], delay_ms: 15000 } }
  );
  expect(response.status()).toBe(202);
  await expect(page.getByRole('progressbar')).toBeVisible();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(
    page.getByText('cancelled', { exact: true }).first()
  ).toBeVisible();
  for (const path of ['/connect', '/settings', '/engines/mock'])
    expect((await request.get(path)).status()).toBe(404);
  expect(errors).toEqual([]);
});

test('detected engine rows have a left toggle and plain version for one executable', async ({
  page
}) => {
  await page.goto('/engines');
  const row = page.getByRole('article', { name: 'mock', exact: true });
  await expect(
    row.getByRole('switch', { name: 'Enable engine mock' })
  ).toBeEnabled();
  await expect(row.getByText('0.1.0', { exact: true })).toBeVisible();
  await expect(row.getByRole('combobox')).toHaveCount(0);
  await expect(
    page.getByText(
      /Add custom engine|Program path|CPU workers|Save version|Add engine|Default/
    )
  ).toHaveCount(0);
  const [toggle, name, version] = await Promise.all([
    row.getByRole('switch').boundingBox(),
    row.locator('.engine-name').boundingBox(),
    row.locator('.engine-version').boundingBox()
  ]);
  expect(toggle!.x + toggle!.width).toBeLessThan(name!.x);
  expect(name!.x + name!.width).toBeLessThan(version!.x);
});
