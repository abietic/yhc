'use strict';

// No executable, build tools, network or local application bundle required.
const fs = require('node:fs');
const {resourceComparison} = require('./package-identity.cjs');

const inputs = process.argv.slice(2).map(file => JSON.parse(fs.readFileSync(file,'utf8')).package);
if (!inputs.length) throw new Error('Expected default receipt followed by comparison receipts');
const results = inputs.map((info,i) => ({input:i+1,...resourceComparison(inputs[0],info)}));
console.log(JSON.stringify(results,null,2));
if (results.some(r => r.status === 'fail')) process.exitCode = 1;
