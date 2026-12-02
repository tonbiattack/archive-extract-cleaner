const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs'); const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname,'../dist/app.js'),'utf8');
function extract(start,end,context) { vm.createContext(context); vm.runInContext(source.slice(source.indexOf(start),source.indexOf(end,source.indexOf(start))),context); }

// 判定したあとの進め方は設定（ui.workflowMode）で切り替える。
//   inline: その場で「今すぐ実行」を促す（既定）
//   batch:  工程バーを出して、あとからまとめて処理する
function harness(settings) {
  const toggles = [];
  const bar = {
    classList: {
      toggle: (name, force) => toggles.push([name, force]),
      add: (name) => toggles.push([name, true]),
      remove: (name) => toggles.push([name, false]),
    },
    querySelector: () => ({ classList: { remove() {}, add() {} } }),
  };
  const current = { textContent: '' };
  const c = {
    state: { settings: settings || null, summary: null, transferLaunched: false },
    document: { getElementById: (id) => (id === 'workflowBar' ? bar : id === 'workflowCurrent' ? current : null) },
    hasScanResult: () => false,
    esc: (value) => String(value),
    modals: [],
    openModal: (modal) => c.modals.push(modal),
    closeModal() {},
    beginDiscard() {},
    openTransferReview() {},
  };
  extract('  function workflowMode(', '  function renderSummary(', c);
  return { c, toggles, current };
}

function withFollowUp(harnessed) {
  extract('  function offerFollowUp(', '  async function undoTriage(', harnessed.c);
  return harnessed;
}

test('mode defaults to inline and batch is recognized', () => {
  assert.equal(harness(null).c.workflowMode(), 'inline');
  assert.equal(harness({ uiWorkflowMode: 'batch' }).c.workflowMode(), 'batch');
  assert.equal(harness({ uiWorkflowMode: 'something' }).c.workflowMode(), 'inline');
});

test('batch shows the workflow bar and inline hides it', () => {
  const batch = harness({ uiWorkflowMode: 'batch' });
  batch.c.applyWorkflowMode();
  assert.equal(JSON.stringify(batch.toggles[0]), '["hidden",false]');
  assert.equal(batch.current.textContent, '対象フォルダをスキャンしてください');

  const inline = harness({ uiWorkflowMode: 'inline' });
  inline.c.applyWorkflowMode();
  assert.equal(JSON.stringify(inline.toggles[0]), '["hidden",true]');
});

test('inline mode offers the next action right away', () => {
  const inline = withFollowUp(harness({ uiWorkflowMode: 'inline' }));
  inline.c.offerFollowUp('discard', [{ id: 'a' }]);
  assert.equal(inline.c.modals.length, 1);
  assert.match(inline.c.modals[0].title, /破棄にしました（1 件）/);
});

test('batch mode keeps the list quiet so items can be processed together', () => {
  const batch = withFollowUp(harness({ uiWorkflowMode: 'batch' }));
  batch.c.offerFollowUp('discard', [{ id: 'a' }]);
  batch.c.offerFollowUp('save', [{ id: 'b' }]);
  assert.equal(batch.c.modals.length, 0);
});
