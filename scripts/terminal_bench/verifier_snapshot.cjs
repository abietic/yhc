// Executed only inside the already attested, offline verifier. Diagnostic
// reports include environment and command lines. Never send those to the host.
const fs = require('node:fs');
function readReport(file) {
  const {O_RDONLY, O_NOFOLLOW, O_NONBLOCK} = fs.constants;
  const fd = fs.openSync(file, O_RDONLY | O_NOFOLLOW | O_NONBLOCK);
  try {
    const info = fs.fstatSync(fd);
    if (!info.isFile() || info.size > 8 * 1024 * 1024) throw new Error('invalid report');
    // Read at most the validated length, even if the file grows mid-read.
    const buf = Buffer.alloc(info.size);
    if (fs.readSync(fd, buf, 0, buf.length, 0) !== buf.length) throw new Error('short report');
    return JSON.parse(buf.toString('utf8'));
  } finally {
    fs.closeSync(fd);
  }
}

function graderChild(pid, eligible) {
  for (let depth = 0; pid > 1 && depth < 64; depth++) {
    const root = '/proc/' + pid;
    const stat = fs.readFileSync(root + '/stat', 'utf8');
    const fields = stat.slice(stat.lastIndexOf(') ') + 2).split(' ');
    if (!eligible.has(pid + ':' + fields[19])) return false;
    if (depth && fs.readFileSync(root + '/cmdline', 'utf8').split('\0').includes('/tests/test.sh')) {
      return true;
    }
    pid = Number(fields[1]);
  }
  return false;
}

function candidate(pid, eligible, file) {
  const root = '/proc/' + pid;
  try {
    const name = fs.readFileSync(root + '/comm', 'utf8').trim();
    if (!/^node( |$)|^vitest/.test(name)) return 0;
    if (!graderChild(pid, eligible)) return 0;
    const marker = 'NODE_OPTIONS=--report-on-signal --report-signal=SIGWINCH --report-filename=' + file;
    if (!fs.readFileSync(root + '/environ', 'utf8').split('\0').includes(marker)) return 0;
    return name.includes('vitest') ? 2 : 1;
  } catch {
    return 0;
  }
}

function project(r) {
  const active = r.libuv.filter(h => h.is_active).slice(0, 512);
  return {
    id: r.header.threadId,
    native: r.nativeStack.slice(0, 64).map(frame => frame.symbol.split(/[ (]/)[0]),
    handles: active.map(h => h.type),
    referenced: active.filter(h => h.is_referenced).map(h => h.type),
  };
}

// Sample before the signal. A blocked event loop may never write the report.
function waits(pid) {
  const tasks = '/proc/' + pid + '/task';
  const result = [];
  for (const tid of fs.readdirSync(tasks).slice(0, 128)) {
    try {
      const base = tasks + '/' + tid;
      const state = fs.readFileSync(base + '/stat', 'utf8').split(') ').pop()[0];
      const wait = fs.readFileSync(base + '/wchan', 'utf8').trim();
      result.push({tid: Number(tid), state, wait});
    } catch {} // The thread may already have exited.
  }
  return result;
}

async function snapshot() {
  const [dir, identities] = process.argv.slice(1);
  const file = dir + '/stall.json';
  const eligible = new Set(identities.split(','));
  const candidates = fs.readdirSync('/proc').filter(s => /^[1-9]\d*$/.test(s))
    .map(pid => [pid, candidate(pid, eligible, file)]).filter(([, rank]) => rank > 0)
    .sort((a, b) => b[1] - a[1] || Number(b[0]) - Number(a[0]));
  if (!candidates.length) return {};
  const pid = Number(candidates[0][0]);
  const fallback = {pid, candidate_count: candidates.length, tasks: waits(pid)};
  try { fs.mkdirSync(dir, {mode: 0o700}); } catch { return fallback; }
  try {
    // SIGWINCH is ignored by default, unlike SIGUSR2. Never signal a host
    // process, a new PID or a Node command without this invocation's options.
    if (!candidate(pid, eligible, file)) return fallback;
    process.kill(pid, 'SIGWINCH');
    for (let i = 0; i < 40; i++) {
      await new Promise(resolve => setTimeout(resolve, 100));
      try {
        const report = readReport(file);
        if (report.header.processId !== pid) break;
        return {...fallback, threads: [report, ...report.workers].slice(0, 64).map(project)};
      } catch {
        // The writer may not have opened or finished the file yet.
      }
    }
    return fallback;
  } catch {
    return fallback;
  } finally {
    try { fs.unlinkSync(file); } catch {}
    try { fs.rmdirSync(dir); } catch {}
  }
}

if (module.parent) module.exports = {readReport};
else snapshot().then(result => process.stdout.write(JSON.stringify(result)));
