import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const core = readFileSync(fileURLToPath(new URL('../internal/web/ui/core.js', import.meta.url)), 'utf8');
assert.ok(core.includes('const mode = opts.mode || \'auto\';'), 'jobs default to auto-close after success in both modes');
assert.ok(core.includes('this.queuedJobDialog(r.job'), 'concurrent jobs queue their completion dialogs');
assert.ok(core.includes("if (mode === 'auto' && !r.state.failed && !action)"), 'failed jobs and required follow-up actions stay visible');
assert.ok(core.includes("if (st.failed || st.action)"), 'quiet jobs still show their failures and follow-up actions');

process.stdout.write('job dialog behavior checks passed\n');
