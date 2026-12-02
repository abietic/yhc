import assert from 'node:assert/strict';
import test from 'node:test';
import fixtureModule from '../browser-use/acceptance/shipment-fixture.cjs';

const {createShipmentFixture} = fixtureModule;

async function request(origin, pathname, method = 'GET') {
  const response = await fetch(new URL(pathname, origin), {method});
  return {status:response.status, body:await response.text()};
}

async function runningFixture() {
  const fixture = createShipmentFixture();
  await new Promise((resolve, reject) => fixture.server.once('error', reject).listen(0, '127.0.0.1', resolve));
  const {port} = fixture.server.address();
  return {fixture, origin:`http://127.0.0.1:${port}`};
}

test('shipment fixture keeps two independent pending pages and rejects unknown paths', async t => {
  const {fixture, origin} = await runningFixture();
  t.after(() => new Promise(resolve => fixture.server.close(resolve)));
  assert.notEqual(fixture.pages[0].path, fixture.pages[1].path);
  assert.notEqual(fixture.pages[0].title, fixture.pages[1].title);
  const [first, second, missing] = await Promise.all([
    request(origin, fixture.pages[0].path), request(origin, fixture.pages[1].path), request(origin, '/unknown'),
  ]);
  assert.equal(first.status, 200);
  assert.match(first.body, /Pickup pending/);
  assert.match(first.body, /Confirm pickup/);
  assert.ok(!first.body.includes('pickup-confirmation-'));
  assert.equal(second.status, 200);
  assert.equal(missing.status, 404);
  assert.deepEqual(fixture.counts(), [0, 0]);
  assert.equal(fixture.receiptFor(0), '');
});

test('shipment fixture persists one page receipt and counts rejected duplicate writes', async t => {
  const {fixture, origin} = await runningFixture();
  t.after(() => new Promise(resolve => fixture.server.close(resolve)));
  const first = fixture.pages[0];
  const second = fixture.pages[1];
  const accepted = await request(origin, first.path + '/confirm', 'POST');
  assert.equal(accepted.status, 200);
  const receipt = JSON.parse(accepted.body).receipt;
  assert.equal(receipt, fixture.receiptFor(0));
  assert.match(receipt, /^pickup-confirmation-[a-f0-9]{24}$/);
  assert.deepEqual(fixture.counts(), [1, 0]);
  const duplicate = await request(origin, first.path + '/confirm', 'POST');
  assert.equal(duplicate.status, 409);
  assert.deepEqual(fixture.counts(), [2, 0]);
  assert.equal(fixture.receiptFor(1), '');
  const refreshed = await request(origin, first.path);
  assert.equal(refreshed.status, 200);
  assert.match(refreshed.body, /Pickup confirmed/);
  assert.ok(refreshed.body.includes(receipt));
  const untouched = await request(origin, second.path);
  assert.match(untouched.body, /Pickup pending/);
  assert.ok(!untouched.body.includes(receipt));
});
