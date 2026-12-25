import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {createHash} from 'node:crypto';
import identity, { samePackage, packageKey } from '../browser-use/acceptance/package-identity.cjs';
import manifest from '../scripts/verify_packaged_artifact.cjs';

import assert from 'node:assert/strict';
import test from 'node:test';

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

function resources(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(),'identity-'));
  t.after(() => fs.rmSync(root,{recursive:true,force:true}));
  const lists = {
    'chat-browser':manifest.browserResources,
    webui:manifest.regularFileList(path.resolve(import.meta.dirname,'../../internal/webui/assets'),'webui'),
    'desktop-renderers':manifest.regularFileList(path.resolve(import.meta.dirname,'../renderers'),'renderers'),
  };
  for (const [folder,files] of Object.entries(lists)) for (const file of [...files].reverse()) {
    const target = path.join(root,folder,file);
    fs.mkdirSync(path.dirname(target),{recursive:true});
    fs.writeFileSync(target,'same');
  }
  return root;
}

test('offline identities keep legacy scores but reject mixed, partial and unknown manifests', () => {
  const resourceSHA256 = Object.fromEntries(['preview','floating','browser','workbench','webui','renderers'].map(k=>[k,'a'.repeat(64)]));
  const current = {...pkg,resourceVersion:1,resourceSHA256};
  assert.equal(packageKey(pkg),JSON.stringify(Object.values(pkg)));
  assert.ok(!samePackage(current,pkg));
  assert.ok(samePackage(current,{...current,resourceSHA256:Object.fromEntries(Object.entries(resourceSHA256).reverse())}));
  for (const invalid of [{resourceVersion:1},{resourceSHA256},{...current,resourceVersion:2},
    {...current,resourceSHA256:{...resourceSHA256,extra:'b'.repeat(64)}},
    ...[undefined,null,['a'.repeat(64)],'f'.repeat(63)].map(preview=>({...current,resourceSHA256:{...resourceSHA256,preview}}))]) {
    assert.equal(packageKey({...pkg,...invalid}),null);
  }
  const cancel = createHash('sha256').update(packageKey(current)).digest('hex');
  assert.equal(identity.resourceComparison(pkg,pkg).status,'untested');
  assert.equal(identity.resourceComparison(current,pkg).status,'fail');
  assert.equal(identity.resourceComparison(current,cancel).status,'match');
  assert.equal(identity.resourceComparison(pkg,cancel).status,'fail');
});

test('resource digests include each path and detect substitutions, missing and unsafe entries', t => {
  const root = resources(t);
  const read = () => ({...pkg,...identity.resourceIdentity(root)});
  const base = read();
  assert.ok(samePackage(base,read()));
  const inputs = {preview:'chat-browser/browser-use/chrome-preview.cjs',floating:'chat-browser/floating-preview/view.js',
    browser:'chat-browser/browser-use/worker.cjs',workbench:'webui/app.mjs',
    webui:'webui/index.html',renderers:'desktop-renderers/sessions/sessions.css'};
  for (const [group,file] of Object.entries(inputs)) {
    const target = path.join(root,file);
    fs.appendFileSync(target,'!');
    const changed = read();
    assert.ok(!samePackage(base,changed));
    assert.deepEqual(identity.resourceComparison(base,changed),{status:'fail',changed:[group]});
    fs.writeFileSync(target,'same');
  }
  const preview = path.join(root,inputs.preview);
  fs.unlinkSync(preview);
  assert.throws(read,/chrome-preview/);
  fs.symlinkSync(path.join(root,inputs.browser),preview);
  assert.throws(read,/unsafe/);
  fs.unlinkSync(preview);
  fs.writeFileSync(preview,'same');
  fs.writeFileSync(path.join(root,'webui','extra'),'same');
  assert.throws(read,/extra/);
});
