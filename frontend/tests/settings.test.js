const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname, '../dist/app.js'), 'utf8');

function extract(context) {
  vm.createContext(context);
  const start = source.indexOf('  function settingsText(');
  const end = source.indexOf('  async function clearCache(', start);
  assert.ok(start > 0 && end > start, 'settings block must be extractable');
  vm.runInContext(source.slice(start, end), context);
}

function makeForm(values) {
  const inputs = Object.entries(values).map(([key, value]) => {
    if (typeof value === 'boolean') {
      return { dataset: { setting: key }, type: 'checkbox', checked: value, value: '' };
    }
    return { dataset: { setting: key }, type: typeof value === 'number' ? 'number' : 'text', checked: false, value: String(value) };
  });
  return { querySelectorAll: () => inputs };
}

function baseContext(extra) {
  return Object.assign(
    {
      esc: (value) => String(value == null ? '' : value),
      fmtBytes: (value) => String(value) + 'B',
      cacheStatusText: () => 'キャッシュ有効',
      archiveStatusText: () => '7z 利用可',
      openModal: () => {},
      closeModal: () => {},
      api: async () => ({}),
      toast: () => {},
      applyAppState: () => {},
      applyWorkflowMode: () => {},
      clearCache: () => {},
      el: () => null,
      state: { settings: null, configPath: 'C:\\Users\\me\\AppData\\Roaming\\archive-extract-cleaner\\config.json', configWarning: '', limits: { maxEntries: 100 } },
    },
    extra || {}
  );
}

// 設定ダイアログは主要な値をフォームで編集できる。
test('settings dialog offers editable fields for config values', () => {
  const dialogs = [];
  const c = baseContext({ openModal: (options) => dialogs.push(options) });
  c.state.settings = {
    archiveSearchEnabled: true,
    archiveSearchDrives: ['E', 'F'],
    archiveSearchRelativePath: 'save',
    archiveSearchRecursive: false,
    archiveSearchMaxDepth: 8,
    archiveSearchMaxEntries: 200000,
    workers: 8,
    archiveTool: 'C:\\7z.exe',
    multiDriveCopyScript: 'C:\\copy.ps1',
    multiDriveCopyPreset: 'daily',
    aiEnabled: false,
    aiModel: 'gpt-4o-mini',
    aiEndpoint: 'https://api.example.com/v1',
    aiKeyEnv: 'MY_KEY',
    aiAllowInsecure: false,
  };
  extract(c);
  c.showSettings();

  assert.equal(dialogs.length, 1);
  assert.equal(dialogs[0].title, '設定');
  const body = dialogs[0].body;
  for (const key of [
    'archiveSearchEnabled',
    'archiveSearchDrives',
    'archiveSearchRelativePath',
    'archiveSearchRecursive',
    'archiveSearchMaxDepth',
    'archiveSearchMaxEntries',
    'workers',
    'archiveTool',
    'multiDriveCopyScript',
    'multiDriveCopyPreset',
    'aiEnabled',
    'aiModel',
    'aiEndpoint',
    'aiKeyEnv',
    'aiAllowInsecure',
  ]) {
    assert.match(body, new RegExp('data-setting="' + key + '"'), key + ' must be editable');
  }
  assert.match(body, /value="E, F"/);
  assert.match(body, /data-setting="archiveSearchEnabled" checked/);
  assert.match(body, /https:\/\/api\.example\.com\/v1/);
  assert.match(body, /APIキーの値そのものは保存しません/);
  const labels = dialogs[0].actions.map((action) => action.label);
  assert.ok(labels.includes('保存'), 'save action must exist');
});

// フォームの値を Settings へ変換する。
test('readSettingsForm parses drives, numbers and checkboxes', () => {
  const c = baseContext();
  c.el = (id) =>
    id === 'settingsForm'
      ? makeForm({
          archiveSearchEnabled: true,
          archiveSearchDrives: 'e, f , g',
          archiveSearchRelativePath: '  save  ',
          archiveSearchRecursive: false,
          archiveSearchMaxDepth: 12,
          archiveSearchMaxEntries: 5000,
          workers: 0,
          archiveTool: ' C:\\7z.exe ',
          multiDriveCopyScript: '',
          multiDriveCopyPreset: ' daily ',
          aiEnabled: false,
          aiModel: 'gpt-4o-mini',
          aiEndpoint: '',
          aiKeyEnv: 'MY_KEY',
          aiAllowInsecure: true,
        })
      : null;
  extract(c);
  const settings = c.readSettingsForm();

  assert.equal(settings.archiveSearchDrives.join(','), 'e,f,g');
  assert.equal(settings.archiveSearchRelativePath, 'save');
  assert.equal(settings.archiveSearchMaxDepth, 12);
  assert.equal(settings.archiveSearchMaxEntries, 5000);
  assert.equal(settings.workers, 0);
  assert.equal(settings.archiveTool, 'C:\\7z.exe');
  assert.equal(settings.multiDriveCopyPreset, 'daily');
  assert.equal(settings.archiveSearchEnabled, true);
  assert.equal(settings.archiveSearchRecursive, false);
  assert.equal(settings.aiAllowInsecure, true);
  assert.equal(settings.configPath, c.state.configPath);
});

// 保存は SaveSettings を呼び、返ってきた値で画面を更新する。
test('saveSettings posts the form values and applies the result', async () => {
  const calls = [];
  let closed = 0;
  const toasts = [];
  const applied = [];
  const c = baseContext({
    api: async (name, payload) => {
      calls.push([name, payload]);
      if (name === 'SaveSettings') return Object.assign({}, payload, { workers: 4 });
      if (name === 'GetState') return { workers: 4, duplicate: { enabled: true } };
      return {};
    },
    closeModal: () => {
      closed += 1;
    },
    toast: (message) => toasts.push(message),
    applyAppState: (info) => applied.push(info),
  });
  c.el = (id) =>
    id === 'settingsForm'
      ? makeForm({ archiveSearchEnabled: false, archiveSearchDrives: 'E', workers: 7, aiEndpoint: 'https://x/v1' })
      : null;
  extract(c);
  await c.saveSettings();

  assert.equal(calls[0][0], 'SaveSettings');
  assert.equal(calls[0][1].workers, 7);
  assert.equal(calls[0][1].archiveSearchEnabled, false);
  assert.equal(calls[0][1].archiveSearchDrives.join(','), 'E');
  assert.equal(calls[1][0], 'GetState');
  assert.equal(closed, 1);
  assert.deepEqual(toasts, ['設定を保存しました']);
  assert.equal(applied.length, 1);
  assert.equal(c.state.settings.workers, 4);
});