import { test, expect } from '@playwright/test';

test('lists every version by type and allows one enabled version per type', async ({ page, request }) => {
  await page.goto('/engines');
  const iso = page.getByRole('heading', { name: 'ISO 9613-2 · Community' });
  const room = page.getByRole('heading', { name: 'Room acoustics' });
  await expect(iso).toBeVisible();
  await expect(room).toBeVisible();
  const isoV1 = page.getByRole('switch', { name: /Enable ISO 9613-2 · Community 4\.5\.6/ });
  const isoV2 = page.getByRole('switch', { name: /Enable ISO 9613-2 · Community 7\.8\.9/ });
  const roomV2 = page.getByRole('switch', { name: /Enable Room acoustics 7\.8\.9/ });
  await expect(isoV1).toBeVisible();
  await expect(isoV2).toBeVisible();
  await expect(roomV2).toBeVisible();
  await isoV1.click();
  await expect(isoV1).toBeChecked();
  await isoV2.click();
  await expect(isoV1).not.toBeChecked();
  await expect(isoV2).toBeChecked();
  await roomV2.click();
  await expect(roomV2).toBeChecked();
  const listing = await (await request.get('http://127.0.0.1:18343/v1/engines')).json();
  expect(listing.engines.find((e: { name: string }) => e.name === 'iso')).toMatchObject({ enabled: true, version: '7.8.9' });
  expect(listing.engines.find((e: { name: string }) => e.name === 'room')).toMatchObject({ enabled: true, version: '7.8.9' });
  expect(listing.engines.every((e: Record<string, unknown>) => !('default' in e))).toBe(true);
  expect((await request.post('http://127.0.0.1:18343/v1/calculations', { data: {} })).status()).toBe(400);
});
