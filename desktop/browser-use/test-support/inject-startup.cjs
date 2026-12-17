'use strict';

// Loaded only in the nested test process. Never bind a port or launch Chrome.
const http = require('node:http');
const { BrowserUseSession } = require('../lib.cjs');
const { chromium } = require('playwright-core');
const fault = process.env.YHC_STARTUP_FAULT;
let listeners = 0;

http.Server.prototype.listen = function (_port, _host, callback) {
  const fail = ++listeners === 2 && fault === 'listen';
  this.address = () => ({ port: 4173 });
  this.close = done => { console.log('listener-closed'); done(); };
  process.nextTick(() => {
    if (fail) this.emit('error', new Error('injected EPERM on listen'));
    else {
      this.emit('listening');
      callback?.();
    }
  });
  return this;
};

BrowserUseSession.prototype.start = async function () {
  console.log('session-attempt');
  if (fault !== 'preview') throw new Error('injected session startup failure');
};
chromium.launch = async () => {
  console.log('preview-attempt');
  throw new Error('injected preview SIGABRT');
};
