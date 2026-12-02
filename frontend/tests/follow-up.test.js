const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs'); const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname,'../dist/app.js'),'utf8');
function extract(start,end,context) { vm.createContext(context); vm.runInContext(source.slice(source.indexOf(start),source.indexOf(end,source.indexOf(start))),context); }

// 判定したその場で次の動作を選べるようにする（あとでまとめて、も選べる）。
function harness() {
  const modals = [];
  const calls = [];
  const c = {workflowMode:()=>"inline",
    openModal: (modal) => modals.push(modal),
    closeModal() {},
    beginDiscard: (selection) => calls.push(['discard', selection.map(item => item.id)]),
    openTransferReview: (ids) => calls.push(['transfer', ids]),
  };
  extract('  function offerFollowUp(', '  async function undoTriage(', c);
  return { c, modals, calls };
}

test('discard offers to move the same items now', () => {
  const h = harness();
  h.c.offerFollowUp('discard', [{ id: 'a' }, { id: 'b' }]);
  assert.equal(h.modals.length, 1);
  assert.match(h.modals[0].title, /破棄にしました（2 件）/);
  assert.equal(h.modals[0].actions.map(action => action.label).join(','), 'あとで,今すぐごみ箱へ移す');
  h.modals[0].actions[1].onClick();
  assert.equal(JSON.stringify(h.calls), JSON.stringify([['discard', ['a', 'b']]]));
});

test('save offers to copy the same items now', () => {
  const h = harness();
  h.c.offerFollowUp('save', [{ id: 'x' }]);
  assert.match(h.modals[0].title, /保存にしました（1 件）/);
  h.modals[0].actions[1].onClick();
  assert.equal(JSON.stringify(h.calls), JSON.stringify([['transfer', ['x']]]));
});

test('hold and unjudged do not interrupt with a follow-up', () => {
  const h = harness();
  h.c.offerFollowUp('hold', [{ id: 'a' }]);
  h.c.offerFollowUp('unjudged', [{ id: 'a' }]);
  assert.equal(h.modals.length, 0);
});

test('transfer review can be limited to the items judged now', async () => {
  const reviewed = [];
  const c = {workflowMode:()=>"inline",
    state: { busy: false },
    transferBtn: { disabled: false },
    window: { Triage: { savedCandidates: (list) => list } },
    api: async () => ({ candidates: [
      { id: 'a', triage: 'save' },
      { id: 'b', triage: 'save' },
    ] }),
    showTransferReview: (review) => reviewed.push(review),
    toast() {},
  };
  extract('  async function openTransferReview(', '  function transferGroups(', c);
  await c.openTransferReview(['b']);
  assert.equal(reviewed.length, 1);
  assert.deepEqual(reviewed[0].candidates.map(candidate => candidate.id), ['b']);
});
