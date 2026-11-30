/**
 * RegionFilter's default region (config defaultRegion).
 *
 * The server writes defaultRegion into <meta name="corescope-default-region">.
 * A visitor with no saved choice gets it; a saved choice, "All" included,
 * always wins; a ?region= link still overrides. The default itself is never
 * saved, so changing it on the server reaches everyone who never chose.
 */
'use strict';
const REPO_ROOT = require('node:path').resolve(__dirname, '..', '..');
const vm = require('node:vm');
const { loadApiBase } = require('./api-base-sandbox');
const fs = require('node:fs');
const assert = require('node:assert');

let passed = 0, failed = 0;
async function test(name, fn) {
  try { await fn(); passed++; console.log(`  ✓ ${name}`); }
  catch (e) { failed++; console.error(`  ✗ ${name}: ${e.message}`); }
}

const REGIONS = { SJC: 'San Jose', SFO: 'San Francisco', SMF: 'Sacramento' };

function buildCtx({ hash, storage: initial, meta }) {
  const storage = Object.assign(Object.create(null), initial || {});
  const ctx = {
    window: {},
    location: { hash: hash || '' },
    document: {
      addEventListener() {}, removeEventListener() {},
      querySelector: (sel) => (meta !== undefined && sel === 'meta[name="corescope-default-region"]'
        ? { getAttribute: (a) => (a === 'content' ? meta : null) } : null),
    },
    localStorage: {
      getItem: (k) => (k in storage ? storage[k] : null),
      setItem: (k, v) => { storage[k] = String(v); },
      removeItem: (k) => { delete storage[k]; },
    },
    fetch: async (url) => ({ json: async () => (url === '/api/config/regions' ? REGIONS : {}) }),
    URLSearchParams, console, setTimeout, clearTimeout,
  };
  ctx.window = ctx;
  vm.createContext(ctx);
  loadApiBase(ctx);
  vm.runInContext(fs.readFileSync(REPO_ROOT + '/public/region-filter.js', 'utf8'), ctx);
  return { rf: ctx.window.RegionFilter, storage };
}

const sel = (rf) => { const s = rf.getSelected(); return s ? Array.from(s) : null; };
const container = () => ({ innerHTML: '', style: {}, querySelector: () => null, contains: () => false });

(async () => {
  console.log('RegionFilter default region');

  await test('a visitor with no saved choice gets the default before init', () => {
    const { rf } = buildCtx({ meta: 'SMF' });
    assert.deepStrictEqual(sel(rf), ['SMF']);
    assert.strictEqual(rf.regionQueryString(), '&region=SMF');
  });

  await test('the default is not saved, even after regions load', async () => {
    const { rf, storage } = buildCtx({ meta: 'SMF' });
    await rf.init(container());
    assert.deepStrictEqual(sel(rf), ['SMF']);
    assert.ok(!('meshcore-region-filter' in storage));
    assert.ok(!('meshcore-region-filter-all' in storage));
  });

  await test('a saved selection wins over the default', () => {
    const { rf } = buildCtx({ meta: 'SMF', storage: { 'meshcore-region-filter': '["SJC"]' } });
    assert.deepStrictEqual(sel(rf), ['SJC']);
  });

  await test('choosing All is remembered and wins over the default next visit', () => {
    const first = buildCtx({ meta: 'SMF' });
    first.rf.setSelected([]);
    assert.strictEqual(first.storage['meshcore-region-filter-all'], '1');
    const next = buildCtx({ meta: 'SMF', storage: first.storage });
    assert.strictEqual(sel(next.rf), null);
  });

  await test('choosing a region after All clears the All marker', () => {
    const { rf, storage } = buildCtx({ meta: 'SMF', storage: { 'meshcore-region-filter-all': '1' } });
    rf.setSelected(['SFO']);
    assert.ok(!('meshcore-region-filter-all' in storage));
    assert.strictEqual(storage['meshcore-region-filter'], '["SFO"]');
  });

  await test('a ?region= link overrides the default and is saved', () => {
    const { rf, storage } = buildCtx({ meta: 'SMF', hash: '#/live?region=SJC' });
    assert.deepStrictEqual(sel(rf), ['SJC']);
    assert.strictEqual(storage['meshcore-region-filter'], '["SJC"]');
  });

  await test('a default the server does not know falls back to all regions', async () => {
    const { rf, storage } = buildCtx({ meta: 'XYZ' });
    await rf.init(container());
    assert.strictEqual(sel(rf), null);
    assert.ok(!('meshcore-region-filter-all' in storage));
  });

  await test('no meta tag, an empty one or the unfilled placeholder means all regions', () => {
    for (const meta of [undefined, '', '__CORESCOPE_DEFAULT_REGION__']) {
      assert.strictEqual(sel(buildCtx({ meta }).rf), null, String(meta));
    }
  });

  await test('several comma-separated codes are all selected', () => {
    assert.deepStrictEqual(sel(buildCtx({ meta: 'SMF, SJC' }).rf), ['SMF', 'SJC']);
  });

  console.log(`\n${passed} passed, ${failed} failed`);
  if (failed > 0) process.exit(1);
})();
