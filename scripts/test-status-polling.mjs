import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const core = readFileSync(fileURLToPath(new URL('../internal/web/ui/core.js', import.meta.url)), 'utf8');
assert.ok(core.includes('if (this.polling) return;'), 'overlapping dashboard polls are skipped');
assert.ok(core.includes('if (document.hidden && this.activeJobCount === 0'), 'hidden tabs pause status polling unless a job is active');
assert.ok(core.includes("document.addEventListener('visibilitychange'"), 'visible tabs refresh status immediately');
assert.ok(core.includes('if (nav.innerHTML !== h) nav.innerHTML = h;'), 'unchanged navigation does not rebuild its DOM');

process.stdout.write('status polling checks passed\n');
