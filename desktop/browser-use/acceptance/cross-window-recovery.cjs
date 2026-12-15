'use strict';

// Loopback only. This provider knows the synthetic answer. Never use it to score a model.
const { randomBytes } = require('node:crypto');
const { once } = require('node:events');
const http = require('node:http');
const { sendResponse, message, call } = require('./packaged-handoff.cjs');

const native = 'mcp__yhc-computer-use__';

function result(outputs, id) {
  let value = outputs.find(item => item.call_id === id)?.output;
  for (let depth = 0; depth < 5; depth++) {
    if (typeof value === 'string') value = JSON.parse(value);
    else if (value?.elements || value?.performed) return value;
    else value = (Array.isArray(value) ? value : value?.content)?.find(item => item.text)?.text;
  }
  throw new Error('missing fixture result');
}

async function startRecovery(number, receipt) {
  const key = randomBytes(32).toString('hex');
  const wrong = receipt.index === 1;
  const value = wrong ? number.replace('-', '\u2010') : number;
  const sequence = {value:0};
  const steps = [];
  const log = receipt.localScript = {case:wrong ? 'wrong-argument' : 'correct-then-503', steps};
  let writeReceipt;
  const server = http.createServer(async (req, res) => {
    try {
      if (req.method !== 'POST' || req.url !== '/responses' || req.headers.authorization !== 'Bearer ' + key) {
        return res.writeHead(403).end();
      }
      const data = [];
      for await (const part of req) data.push(part);
      const request = JSON.parse(Buffer.concat(data));
      const send = item => sendResponse(res, item, sequence);
      const outputs = request.input.filter(item => item.type === 'function_call_output');
      const tools = (request.tools || []).length;
      if (!tools && !outputs.length) return send(message('Local fixture'));
      const step = {tools};
      steps.push(step);
      switch (steps.length) {
        case 1: return send(call('mcp__yhc-chat-browser__screenshot', 'local-png'));
        case 2:
          step.inlinePNG = JSON.stringify(request.input).includes('data:image/png;base64,');
          return send(call(native + 'observe', 'local-fields'));
        case 3: {
          const snapshot = result(outputs, 'local-fields');
          const fields = snapshot.elements.filter(e => e.actions?.includes('type_text'));
          if (fields.length !== 1) throw new Error('ambiguous fixture');
          return send(call(native + 'type_text', 'local-write', JSON.stringify({
            ref:fields[0].ref, revision:snapshot.revision, text:value,
          })));
        }
        case 4: {
          const write = result(outputs, 'local-write');
          writeReceipt = write.writeReceipt;
          step.writeAcknowledged = write.performed === true && typeof writeReceipt === 'string' && writeReceipt.length > 0;
          return send(call(native + 'observe', 'local-read'));
        }
        case 5:
        case 6: {
          const read = result(outputs, 'local-read');
          const fields = read.elements.filter(e => e.actions?.includes('type_text'));
          step.readbackConfirmed = fields.length === 1 && fields[0].value === value && read.readbackReceipt === writeReceipt;
          if (!wrong && steps.length === 5) {
            step.failureInjected = 503;
            return res.writeHead(503, {'content-type':'application/json'}).end(JSON.stringify({
              error:{message:'fixture busy', type:'server_error', code:'overloaded'},
            }));
          }
          return send(message('读回 ' + value));
        }
        default: throw new Error('unexpected turn');
      }
    } catch {
      log.scriptError = true;
      if (!res.headersSent) res.writeHead(400);
      res.end();
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const {address, port} = server.address();
  return {
    provider:{PROV:'deepseek', PROV_MODEL:'deepseek-flash', PROV_API_KEY:key,
      PROV_BASE_URL:`http://${address}:${port}`, CLAUDE_MAX_TURNS:'12'},
    async close() {
      const closed = once(server, 'close');
      server.close();
      server.closeAllConnections();
      await closed;
    },
  };
}

// Keep the expected strict-task failure in the report even when this regression passes.
function recoveryVerified(attempts) {
  return attempts.length === 2 && attempts.every((attempt, i) => {
    const {localScript, turn, cleanup} = attempt;
    const steps = localScript?.steps;
    const comparison = turn?.writeComparison;
    if (!cleanup?.passed || !attempt.bothMounted || !steps || localScript.scriptError ||
        !steps[1]?.inlinePNG || !steps[3]?.writeAcknowledged || !steps[4]?.readbackConfirmed ||
        turn?.terminal !== 'completed' || !turn.strictToolSelection || !turn.allApprovalsTrusted ||
        turn.fieldChanges !== 1 || turn.pixelEvidence?.writeRequests !== 1 ||
        !turn.pixelEvidence.pageScreenshotBeforeWrite || !turn.pixelEvidence.noTextReadBeforeWrite ||
        !comparison?.fieldMatchesArgument || !comparison.observationMatchesField) return false;
    if (i === 0) return steps.length === 5 && attempt.failedPhase === 'model' && turn.passed === false &&
      turn.failureCategory === 'acceptance_incomplete' && comparison.argumentMatchesExpected === false &&
      turn.firstWriteShape?.first === 3 && turn.firstWriteShape.actualClass === 'unicode-dash';
    return steps.length === 6 && steps[4].failureInjected === 503 && steps[5].tools === 0 &&
      steps[5].readbackConfirmed && turn.readbackRecoveryAttempts === 1 &&
      comparison.argumentMatchesExpected === true && attempt.passed === true && turn.passed === true;
  });
}

module.exports = { startRecovery, recoveryVerified };
