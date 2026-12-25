'use strict';

const { execFileSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const files = {
  appArchiveSHA256:'app.asar', backendSHA256:'bin/yhc',
  nativeHelperSHA256:'bin/yhc-computer', browserDriverSHA256:'chat-browser/browser-use/lib.cjs',
};

const groups = ['preview','floating','browser','workbench','webui','renderers'];
const digest = bytes => createHash('sha256').update(bytes).digest('hex');

function resourceGroup(file) {
  if (file === 'chat-browser/browser-use/chrome-preview.cjs') return 'preview';
  if (file.startsWith('chat-browser/floating-preview/')) return 'floating';
  if (file.startsWith('chat-browser/')) return 'browser';
  if (file === 'webui/app.mjs') return 'workbench';
  return file.startsWith('webui/') ? 'webui' : 'renderers';
}

// Only the collector loads the build tools. Hash the packaged bytes, not the
// checkout. Use the same allowlist and regular-file rules as afterPack.
function resourceIdentity(resources) {
  const {browserResources, regularFileList} = require('../../scripts/verify_packaged_artifact.cjs');
  const desktop = path.resolve(__dirname,'../..');
  const expected = {
    'chat-browser':browserResources,
    webui:regularFileList(path.resolve(desktop,'../internal/webui/assets'),'source webui'),
    'desktop-renderers':regularFileList(path.join(desktop,'renderers'),'source renderers'),
  };
  const entries = Object.fromEntries(groups.map(key => [key,[]]));
  for (const [folder,files] of Object.entries(expected)) {
    const actual = regularFileList(path.join(resources,folder),folder);
    const missing = files.find(file => !actual.includes(file));
    if (missing) throw new Error('Missing resource: '+folder+'/'+missing);
    for (const name of actual) {
      const file = folder+'/'+name;
      if (!files.includes(name)) throw new Error('Unexpected resource: '+file);
      entries[resourceGroup(file)].push([file,digest(fs.readFileSync(path.join(resources,file)))]);
    }
  }
  const hashes = groups.map(key => [key,digest(JSON.stringify(entries[key]))]);
  return {resourceVersion:1,resourceSHA256:Object.fromEntries(hashes)};
}

async function packageIdentity(app) {
  const resources = path.join(app,'Contents/Resources');
  const backend = path.join(resources, files.backendSHA256);
  const {commit, modified, arch} = JSON.parse(execFileSync(backend, ['version','--output-format','json']));
  const info = {commit, modified, arch};
  for (const [field, file] of Object.entries(files)) {
    const hash = createHash('sha256');
    for await (const part of fs.createReadStream(path.join(resources,file))) hash.update(part);
    info[field] = hash.digest('hex');
  }
  return {...info,...resourceIdentity(resources)};
}

// Offline comparison must never run an executable or infer missing fields.
function packageKey(info) {
  const valid = (value, pattern) => typeof value === 'string' && pattern.test(value);
  if (!valid(info?.commit,/^[0-9a-f]{40}$/) || typeof info.modified !== 'boolean' ||
      !['arm64','amd64'].includes(info.arch)) return null;
  const hashes = Object.keys(files).map(key => info[key]);
  if (!hashes.every(value => valid(value,/^[0-9a-f]{64}$/))) return null;
  const key = [info.commit,info.modified,info.arch,...hashes];
  if (!Object.hasOwn(info,'resourceVersion') && !Object.hasOwn(info,'resourceSHA256')) return JSON.stringify(key);
  const resources = info.resourceSHA256;
  if (info.resourceVersion !== 1 || !resources || Object.keys(resources).length !== groups.length ||
      !groups.every(k => Object.hasOwn(resources,k) && valid(resources[k],/^[0-9a-f]{64}$/))) return null;
  return JSON.stringify([...key,info.resourceVersion,...groups.map(k => resources[k])]);
}

function samePackage(left, right) {
  const key = packageKey(left);
  return key !== null && key === packageKey(right);
}

// Separate from the action oracles. Cancellation records only the opaque
// package ID. A plugin build still needs the full backend-only proof.
function resourceComparison(base, candidate) {
  const key = packageKey(base);
  if (!key || base.modified) return {status:'fail',field:'baseline'};
  if (typeof candidate === 'string') {
    if (candidate !== digest(key)) return {status:'fail',field:'packageID'};
  } else {
    if (!packageKey(candidate)) return {status:'fail',field:'package'};
    if (base.resourceVersion !== candidate.resourceVersion) return {status:'fail',field:'resourceVersion'};
    const changed = groups.filter(k => base.resourceSHA256?.[k] !== candidate.resourceSHA256?.[k]);
    if (changed.length) return {status:'fail',changed};
    if (candidate.modified && candidate.comparison?.backendOnly === true) {
      candidate = {...candidate,modified:false,backendSHA256:candidate.comparison.baseline?.backendSHA256};
    }
    if (!samePackage(base,candidate)) return {status:'fail',field:'package'};
  }
  return {status:base.resourceVersion ? 'match' : 'untested'};
}

module.exports = {packageIdentity, packageKey, samePackage, resourceIdentity, resourceComparison};
