import assert from 'node:assert/strict';
import test from 'node:test';
import { samePackage, packageKey } from '../browser-use/acceptance/package-identity.cjs';

const pkg = {commit:'a'.repeat(40), modified:false, arch:'arm64',
  appArchiveSHA256:'1'.repeat(64), backendSHA256:'2'.repeat(64),
  nativeHelperSHA256:'3'.repeat(64), browserDriverSHA256:'4'.repeat(64)};

test('package identity requires every component and explicit build state', () => {
  assert.ok(samePackage(pkg, {...pkg, unrelated:true}));
  for (const field of Object.keys(pkg)) {
    const missing = {...pkg};
    delete missing[field];
    assert.equal(packageKey(missing), null);
    assert.equal(samePackage(missing, missing), false);
    assert.equal(samePackage(pkg, missing), false);
  }
  for (const bad of [null, 0, 'false']) assert.equal(packageKey({...pkg,modified:bad}), null);
  assert.equal(packageKey({...pkg,backendSHA256:'a'.repeat(63)}), null);
});

test('mixed commits, architectures, archives, helpers or backends cannot be counted together', () => {
  for (const field of Object.keys(pkg)) {
    const other = {...pkg,[field]:({commit:'b'.repeat(40),arch:'amd64',modified:true})[field] ?? 'f'.repeat(64)};
    assert.ok(packageKey(other));
    assert.equal(samePackage(pkg, other), false);
  }
});
