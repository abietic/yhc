'use strict';

const { execFileSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const files = {
  appArchiveSHA256:'app.asar', backendSHA256:'bin/yhc',
  nativeHelperSHA256:'bin/yhc-computer', browserDriverSHA256:'chat-browser/browser-use/lib.cjs',
};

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
  return info;
}

// Offline comparison must never run an executable or infer missing fields.
function packageKey(info) {
  const valid = (value, pattern) => typeof value === 'string' && pattern.test(value);
  if (!valid(info?.commit,/^[0-9a-f]{40}$/) || typeof info.modified !== 'boolean' ||
      !['arm64','amd64'].includes(info.arch)) return null;
  const hashes = Object.keys(files).map(key => info[key]);
  if (!hashes.every(value => valid(value,/^[0-9a-f]{64}$/))) return null;
  return JSON.stringify([info.commit,info.modified,info.arch,...hashes]);
}

function samePackage(left, right) {
  const key = packageKey(left);
  return key !== null && key === packageKey(right);
}

module.exports = {packageIdentity, packageKey, samePackage};
