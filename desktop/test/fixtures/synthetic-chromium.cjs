#!/usr/bin/env node
'use strict';

// The real guardian writes NUL-delimited commands to fd 3 and reads fd 4.
const fs = require('node:fs');
const out = fs.createWriteStream(null, { fd: 4 });
let input = Buffer.alloc(0);
fs.createReadStream(null, { fd: 3 }).on('data', chunk => {
  input = Buffer.concat([input, chunk]);
  for (;;) {
    const end = input.indexOf(0);
    if (end < 0) return;
    const { id, method, params, sessionId } = JSON.parse(input.subarray(0, end));
    input = input.subarray(end + 1);
    out.write(JSON.stringify({ id, result: { ok: true } }) + '\0');
    const event = { method: 'Synthetic.event', params: { method, text: params.text }, sessionId };
    out.write(JSON.stringify(event) + '\0');
  }
});
