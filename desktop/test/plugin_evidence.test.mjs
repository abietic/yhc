import assert from 'node:assert/strict';
import test from 'node:test';
import { verifyPluginEvidence } from '../browser-use/acceptance/verify-plugin-evidence.cjs';

const base = {
  commit: 'a'.repeat(40),
  arch: 'arm64',
  modified: false,
  backendSHA256: '0'.repeat(64),
  nativeHelperSHA256: '1'.repeat(64),
  appArchiveSHA256: '2'.repeat(64),
  browserDriverSHA256: '3'.repeat(64),
};

function report(project = false) {
  const fixture = project ? 'project' : 'plugins',
    planned = project ? 1 : 2;
  const comparison = {
    backendOnly: true,
    linked: ['project-turns', 'scoped-contributions'],
    baseline: {
      reproduced: true,
      linked: [],
      backendSHA256: base.backendSHA256,
      entries: 3,
      restSHA256: '4'.repeat(64),
    },
  };
  const cases = [
    ['check', 'fixture.turns', 'example.catalog-status', 'check'],
    ['check', 'example.catalog-status', 'fixture.turns', 'check'],
  ];
  const page = 'mcp__yhc-chat-browser__observe',
    observe = 'mcp__yhc-computer-use__observe';
  const transfer = [page, observe, page, observe, page, observe, 'mcp__yhc-computer-use__type_text', observe];
  const outcomes = [
    'page_value_matched',
    'field_value_absent',
    'page_value_matched',
    'field_value_absent',
    'page_value_matched',
    'field_value_absent',
    'write_acknowledged',
    'field_value_matched',
  ];
  const attempts = cases.slice(0, planned).map((ops, i) => ({
    index: i + 1,
    bothMounted: true,
    passed: true,
    preview: { neverOpened: true, stayedClosed: true },
    pickers: [
      ['popup', 'target', 'selection', 'allow'].map((stage, n) => ({
        stage,
        result: 'one',
        elapsedMs: n + 5,
      })),
    ],
    cleanup: {
      passed: true,
      browserDetached: true,
      windowDetached: true,
      windowStillReady: true,
      fixtureRemoved: true,
      remainingProcesses: 0,
      remainingControlDirectories: 0,
    },
    turn: {
      passed: true,
      businessComplete: true,
      fieldChanges: 1,
      terminal: 'completed',
      strictToolSelection: true,
      allApprovalsTrusted: true,
      answerMatches: true,
      readBack: true,
      answeredPermissions: 4,
      panelClicks: 4,
      trustedPanelClicks: 4,
      toolBatches: transfer.map((t) => [t]),
      toolOutcomes: outcomes.map((outcome) => [{ outcome, argumentMatchesExpected: true }]),
      writeComparison: {
        argumentMatchesExpected: true,
        fieldMatchesArgument: true,
        fieldMatchesExpected: true,
        observationMatchesField: true,
      },
    },
    plugins: {
      passed: true,
      phases: ops.map((op, n) => {
        const present = n < (i === 0 ? 2 : 1),
          state = present ? 'ready' : 'absent';
        const probe = {
          builtin: true,
          op,
          turns: (i === 0 ? [0, 1, 1, 1] : [0, 1, 2, 2])[n],
          registered: +present,
          unregistered: +present,
          'catalog-check': state,
          'catalog-status': state,
          tool: state,
        };
        if (project && op === 'check')
          probe.projects = {
            step: 'done',
            passed: true,
            childExit: true,
            abortedBeforeCommit: true,
            closedAfterFailure: true,
            rollbackRejected: true,
            retryOnce: true,
            providerRetained: true,
            switchAndClose: true,
            cold: true,
            liveRetryOnce: true,
          };
        return {
          op,
          probe,
          sameMounts: true,
          ...(n < 2 ? { approvals: 2 } : {}),
          ...(n < 3 ? { projected: [present, true, true, true] } : {}),
        };
      }),
    },
  }));
  return {
    mode: 'local-scenario',
    fixture,
    planned,
    attempts,
    package: { ...base, modified: true, comparison, backendSHA256: (project ? '6' : '5').repeat(64) },
    noPreview: true,
    interrupted: false,
    passed: true,
    fixtureRemoved: true,
    dailyChromePreserved: true,
    addedDockTiles: 0,
  };
}

test('only two matching backend-only reports complete the special checks', () => {
  const verify = (...r) => verifyPluginEvidence(base, r);
  assert.equal(verify(report(), report(true)).passed, true);
  assert.equal(verify(report()).results.project.status, 'untested');
  assert.equal(verify(report(), report()).results.plugins.field, 'duplicate');
  for (const mutate of [
    (r) => (r.passed = false),
    (r) => (r.package.arch = 'amd64'),
    (r) => r.package.comparison.baseline.linked.push('unexpected'),
    (r) => (r.package.modified = false),
    (r) => r.attempts[0].turn.fieldChanges++,
    (r) => (r.attempts[0].turn.toolBatches[2] = ['Bash']),
  ]) {
    const sample = report();
    mutate(sample);
    assert.equal(verify(sample, report(true)).passed, false);
  }
});

test('the original six contradictory receipts identify both round and field', () => {
  const cases = [
    [false, 1, (r) => r.attempts[0].plugins.phases.pop(), 'plugins.phases.length'],
    [false, 2, (r) => (r.attempts[1].plugins.phases[1].sameMounts = false), 'plugins.phases[1].sameMounts'],
    [false, 2, (r) => (r.attempts[1].plugins = r.attempts[0].plugins), 'plugins.phases[1].op'],
    [
      true,
      1,
      (r) => delete r.attempts[0].plugins.phases[0].probe.projects.childExit,
      'plugins.phases[0].probe.projects.childExit',
    ],
    [
      true,
      1,
      (r) => (r.attempts[0].plugins.phases[3].probe.projects.cold = false),
      'plugins.phases[3].probe.projects.cold',
    ],
    [true, 1, (r) => (r.attempts[0].cleanup.remainingProcesses = 1), 'cleanup.remainingProcesses'],
  ];
  for (const [project, round, mutate, field] of cases) {
    const sample = report(project);
    mutate(sample);
    const row = verifyPluginEvidence(base, [sample]).results[sample.fixture];
    assert.deepEqual([row.status, row.reportedPass, row.round, row.field], ['fail', true, round, field]);
  }
});
