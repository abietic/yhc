import assert from 'node:assert/strict';
import test from 'node:test';
import acceptance from '../browser-use/acceptance/cancel-session.cjs';

const { isStaleBrowserIDRejection, safePackageIdentity, staleBrowserMessage } = acceptance;

test('only the fixed backend old-browser message is accepted as a stale ID rejection', () => {
  assert.equal(isStaleBrowserIDRejection(new Error(staleBrowserMessage)), true);
  assert.equal(isStaleBrowserIDRejection(new Error('Browser control unavailable.')), false);
  assert.equal(isStaleBrowserIDRejection(new Error('browser-use control request timed out')), false);
  assert.equal(isStaleBrowserIDRejection(new Error('refresh the current browser status')), false);
});

test('package acceptance requires a complete unmodified package identity', () => {
  const identity = {
    commit: 'a'.repeat(40), modified: false, arch: 'arm64',
    appArchiveSHA256: 'b'.repeat(64), backendSHA256: 'c'.repeat(64),
    nativeHelperSHA256: 'd'.repeat(64), browserDriverSHA256: 'e'.repeat(64),
  };
  assert.match(safePackageIdentity(identity), /^[0-9a-f]{64}$/);
  assert.throws(() => safePackageIdentity({ ...identity, modified: true }), /unmodified/);
  assert.throws(() => safePackageIdentity({ ...identity, backendSHA256: 'bad' }), /incomplete/);
});
