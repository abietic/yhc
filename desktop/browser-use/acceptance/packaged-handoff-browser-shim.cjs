'use strict';

// The packaged Desktop starts Playwright MCP through npm.  This test-only
// preload confines its Chrome spawn to the generated profile and replaces the
// branded Chrome path with the caller-supplied Chrome for Testing binary.
const childProcess = require('node:child_process');
const fs = require('node:fs');

// The live provider belongs to the packaged Go backend. npm and its driver
// only need the browser fixture environment.
if (!process.versions.electron) delete process.env.PROV_API_KEY;

const originalSpawn = childProcess.spawn;

childProcess.spawn = function spawnFixtureBrowser(binary, args, options) {
  if (typeof binary !== 'string' || !/\.app\/Contents\/MacOS\//.test(binary)) {
    return originalSpawn.call(this, binary, args, options);
  }
  if (!binary.endsWith('/Google Chrome') ||
      !Array.isArray(args) ||
      !args.includes(`--user-data-dir=${process.env.YHC_FIXTURE_PROFILE}`) ||
      !args.includes('--profile-directory=Profile 2')) {
    throw new Error('unexpected fixture browser destination');
  }
  const connection = new URL(args.at(-1));
  if (connection.protocol !== 'chrome-extension:' || connection.hostname !== 'mmlmfjhmonkocbjadbfplnigmagldckm' ||
      connection.pathname !== '/connect.html' || connection.searchParams.has('token')) {
    throw new Error('unexpected fixture extension request');
  }
  fs.writeFileSync(process.env.YHC_FIXTURE_MARKER, 'explicit-profile', { mode: 0o600 });
  return originalSpawn.call(this, process.env.YHC_FIXTURE_BINARY, args, options);
};
