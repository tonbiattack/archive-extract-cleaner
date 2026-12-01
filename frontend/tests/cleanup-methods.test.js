const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname, '../dist/app.js'), 'utf8');

function render(canZip) {
  const start = source.indexOf('  function moveKindLabel(');
  const end = source.indexOf('  function updateMoveAggregate()', start);
  assert.ok(start >= 0 && end > start);
  const option = {id:'a', name:'A', canFolder:true, canZip, canBoth:true, targets:[{kind:'folder',path:'C:\\folder'}, {kind:'zip',path:'C:\\file.zip'}]};
  const state = {moveOptions:[option], moveMethods:new Map([['a','folder']])};
  let dialog;
  const context = {state, esc:String, fmtBytes:String, verdictBadge:()=>'', openModal:d=>dialog=d, closeModal:()=>{}, confirmMoveMethods:()=>{}, updateMoveAggregate:()=>{}, MOVE_METHOD_LABEL:{}};
  vm.createContext(context);
  vm.runInContext(source.slice(start,end), context);
  context.showMoveMethodDialog();
  return {dialog, context, state};
}

test('cleanup offers folder moves and zip only when the backend allows it', () => {
  const allowed = render(true);
  assert.match(allowed.dialog.body, /value="folder"/);
  assert.match(allowed.dialog.body, /value="zip"/);
  assert.match(allowed.dialog.body, /ZIPのみ/);
  assert.doesNotMatch(allowed.dialog.body, /value="zip"[^>]*disabled/);
  assert.equal(allowed.context.buildMoveRequests().valid, true);

  const denied = render(false);
  assert.match(denied.dialog.body, /value="zip"[^>]*disabled/);
  assert.match(denied.dialog.body, /破棄/);
  // ZIPとフォルダの両方は、どの場合もこのダイアログでは選ばせない。
  assert.doesNotMatch(allowed.dialog.body, /value="both"/);
  assert.doesNotMatch(denied.dialog.body, /value="both"/);
});

test('the move dialog only builds folder requests and never both', () => {
  const { context, state } = render(true);
  assert.equal(context.buildMoveRequests().valid, true);
  for (const method of ['zip', 'both']) {
    state.moveMethods.set('a', method);
    assert.equal(context.buildMoveRequests().valid, false, `${method} must not be built by the folder dialog`);
  }
});
