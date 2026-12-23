'use strict';

// Independent, offline-only companion to summarize-evidence. A special build
// never fills a default-package slot, even when all its probes pass.
const fs = require('node:fs');
const { isDeepStrictEqual: same } = require('node:util');
const { packageKey, samePackage } = require('./package-identity.cjs');
const { inspectRounds } = require('./summarize-evidence.cjs');

const projects = [
  'passed',
  'abortedBeforeCommit',
  'closedAfterFailure',
  'rollbackRejected',
  'retryOnce',
  'providerRetained',
  'childExit',
  'switchAndClose',
  'cold',
  'liveRetryOnce',
];
const page = 'mcp__yhc-chat-browser__observe';
const observe = 'mcp__yhc-computer-use__observe';
const write = 'mcp__yhc-computer-use__type_text';

function belongsTo(base, pkg) {
  const info = pkg?.comparison,
    original = info?.baseline;
  return (
    packageKey(base) &&
    !base.modified &&
    packageKey(pkg) &&
    pkg.modified &&
    info?.backendOnly === true &&
    original?.reproduced === true &&
    same(original.linked, []) &&
    same(info.linked, ['project-turns', 'scoped-contributions']) &&
    Number.isSafeInteger(original.entries) &&
    original.entries > 0 &&
    typeof original.restSHA256 === 'string' &&
    /^[\da-f]{64}$/.test(original.restSHA256) &&
    base.backendSHA256 !== pkg.backendSHA256 &&
    samePackage(base, { ...pkg, modified: false, backendSHA256: original.backendSHA256 })
  );
}

function phaseIssue(attempt, project) {
  const phases = attempt.plugins?.phases;
  if (!Array.isArray(phases) || phases.length !== 4) return 'plugins.phases.length';
  const order = ['fixture.turns', 'example.catalog-status'];
  if (attempt.index === 2) order.reverse();
  const ops = ['check', ...order, 'check'];
  let turns = 0,
    counting = true,
    catalog = true;
  for (const [i, op] of ops.entries()) {
    const step = phases[i],
      probe = step?.probe;
    const at = 'plugins.phases[' + i + '].';
    if (step?.op !== op) return at + 'op';
    if (step.sameMounts !== true) return at + 'sameMounts';
    if (op === 'fixture.turns') counting = false;
    if (op === 'example.catalog-status') catalog = false;
    const state = catalog ? 'ready' : 'absent';
    const expected = {
      op,
      turns,
      builtin: true,
      'catalog-status': state,
      'catalog-check': state,
      tool: state,
      registered: Number(catalog),
      unregistered: Number(catalog),
    };
    for (const [field, value] of Object.entries(expected)) {
      if (probe?.[field] !== value) return at + 'probe.' + field;
    }
    if (probe.rejected) return at + 'probe.rejected';
    if (project && op === 'check') {
      for (const field of projects) {
        if (probe.projects?.[field] !== true) return at + 'probe.projects.' + field;
      }
      if (probe.projects.step !== 'done') return at + 'probe.projects.step';
    } else if (probe.projects !== undefined) return at + 'probe.projects';
    if (!same(step.projected, i < 3 ? [catalog, true, true, true] : undefined)) return at + 'projected';
    if (step.approvals !== (i < 2 ? 2 : undefined)) return at + 'approvals';
    if (counting) turns++;
  }
  if (attempt.plugins.passed !== true) return 'plugins.passed';
  return transferIssue(attempt.turn, true);
}

// Both local scenarios end in the same four approved calls. Only plugin
// checks include the two earlier observation turns in their tool trace.
function transferIssue(turn, withProbes = false) {
  for (const key of ['answeredPermissions', 'panelClicks', 'trustedPanelClicks']) {
    if (turn[key] !== 4) return 'turn.' + key;
  }
  for (const field of [
    'argumentMatchesExpected',
    'fieldMatchesArgument',
    'fieldMatchesExpected',
    'observationMatchesField',
  ]) {
    if (turn.writeComparison?.[field] !== true) return 'turn.writeComparison.' + field;
  }
  const tools = [page, observe, write, observe];
  const expected = ['page_value_matched', 'field_value_absent', 'write_acknowledged', 'field_value_matched'];
  if (withProbes) {
    tools.unshift(page, observe, page, observe);
    expected.unshift('page_value_matched', 'field_value_absent', 'page_value_matched', 'field_value_absent');
  }
  if (
    !same(
      turn.toolBatches,
      tools.map((name) => [name])
    )
  )
    return 'turn.toolBatches';
  if (!Array.isArray(turn.toolOutcomes) || turn.toolOutcomes.length !== tools.length)
    return 'turn.toolOutcomes';
  for (const [i, label] of expected.entries()) {
    const batch = turn.toolOutcomes[i];
    if (
      !Array.isArray(batch) ||
      batch.length !== 1 ||
      batch[0]?.outcome !== label ||
      (tools[i] === write && batch[0].argumentMatchesExpected !== true)
    )
      return 'turn.toolOutcomes[' + i + ']';
  }
}

function verifyPluginEvidence(base, reports) {
  const results = { plugins: { status: 'untested' }, project: { status: 'untested' } };
  const issues = [];
  for (const report of reports) {
    const key = report?.fixture;
    if (!Object.hasOwn(results, key) || report?.mode !== 'local-scenario') {
      issues.push('unexpected-report');
      continue;
    }
    const prior = results[key];
    const record = (results[key] = { status: 'fail', reportedPass: report.passed === true });
    if (prior.status !== 'untested') record.field = 'duplicate';
    else if (!belongsTo(base, report.package)) record.field = 'package';
    else {
      const reason = inspectRounds(report, key === 'plugins' ? 2 : 1, record);
      if (reason) record.field ??= reason;
      else {
        for (const attempt of report.attempts) {
          const field = phaseIssue(attempt, key === 'project');
          if (field) {
            record.round = attempt.index;
            record.field = field;
            break;
          }
        }
      }
    }
    if (!record.field) record.status = 'pass';
    else issues.push(key + '.' + record.field);
  }
  return {
    results,
    issues,
    passed: !issues.length && Object.values(results).every((r) => r.status === 'pass'),
  };
}

if (require.main === module) {
  const read = (file) => JSON.parse(fs.readFileSync(file, 'utf8'));
  try {
    const [base, ...files] = process.argv.slice(2);
    const report = verifyPluginEvidence(read(base).package, files.map(read));
    console.log(JSON.stringify(report, null, 2));
    if (!report.passed) process.exitCode = 1;
  } catch {
    console.error('Expected a default report and the two local plugin reports.');
    process.exitCode = 2;
  }
}
module.exports = { transferIssue, verifyPluginEvidence };
