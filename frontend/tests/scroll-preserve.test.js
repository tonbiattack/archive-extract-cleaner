const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs'); const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname,'../dist/app.js'),'utf8');
function extract(start,end,context) { vm.createContext(context); vm.runInContext(source.slice(source.indexOf(start),source.indexOf(end,source.indexOf(start))),context); }

// 破棄や仕分けのあとで一覧を作り直すと、renderRows が高さを 0 にして
// ブラウザが scrollTop を丸めてしまい、先頭へ戻っていた。
test('rebuilding the rows keeps the scroll position', () => {
  const rendered = [];
  const c = {
    state: { total: 1000, pages: new Map(), loading: new Map(), initialLoaded: true, lastRowIndex: 4, pendingScrollHeight: 0 },
    sizing: { row: () => 30 },
    tableScroll: { scrollTop: 9000 },
    cancelDragSelection() {},
    updateEmptyState() {},
    renderRows: () => rendered.push('render'),
  };
  extract('  function clearRows(', '  function reloadRows(', c);
  c.clearRows(false);
  assert.equal(rendered.length, 1);
  assert.equal(c.state.pendingScrollHeight, 30000);
  assert.equal(c.tableScroll.scrollTop, 9000);
});

test('clearing for a new search drops the kept height', () => {
  const c = {
    state: { total: 1000, pages: new Map(), loading: new Map(), initialLoaded: true, lastRowIndex: 4, pendingScrollHeight: 0 },
    sizing: { row: () => 30 },
    tableScroll: { scrollTop: 9000 },
    cancelDragSelection() {},
    updateEmptyState() {},
    renderRows() {},
  };
  extract('  function clearRows(', '  function reloadRows(', c);
  c.clearRows(true);
  assert.equal(c.state.pendingScrollHeight, 0);
});

test('the spacer keeps the old height while the new page loads', () => {
  const c = {
    state: { total: 0, pendingScrollHeight: 30000 },
    sizing: { row: () => 30 },
    tableScroll: { scrollTop: 9000, clientHeight: 600 },
    virtualEl: { style: {} },
    emptyState: { classList: { add() {}, remove() {} } },
    document: { activeElement: null },
    rowsEl: { innerHTML: '', style: {} },
    OVERSCAN: 0, PAGE_SIZE: 100,
    getRow: () => null,
    updateEmptyState() {},
  };
  extract('  function renderRows(', '  function updateEmptyState(', c);
  c.renderRows();
  assert.equal(c.virtualEl.style.height, '30000px');
});
