// Harness minimal tanpa dependensi (hanya Node 18+): menjalankan skrip pre-request dan test koleksi Postman di docs/postman/ terhadap API sungguhan.
// BUKAN pengganti Postman atau newman: hanya meniru bagian kecil pm.* dan assertion chai yang dipakai koleksi ini.
// Pemakaian: node scripts/postman-harness.js <koleksi.json> <environment.json> [kunci=nilai ...]   (kunci=nilai menimpa variabel environment)
const fs = require('fs'), vm = require('vm'), assert = require('assert');
const [,, colPath, envPath, ...ov] = process.argv;
const col = JSON.parse(fs.readFileSync(colPath, 'utf8')), envf = JSON.parse(fs.readFileSync(envPath, 'utf8'));
const env = {}; envf.values.forEach(v => env[v.key] = v.value);
ov.forEach(kv => { const i = kv.indexOf('='); env[kv.slice(0, i)] = kv.slice(i + 1); });
const sub = (s, local) => String(s).replace(/\{\{([^}]+)\}\}/g, (m, k) => (k in local ? local[k] : (k in env ? env[k] : m)));
function expect(val) {
  let neg = false;
  const chk = (ok, msg) => { if (neg ? ok : !ok) throw new assert.AssertionError({ message: (neg ? 'NOT ' : '') + msg + ' | nilai: ' + JSON.stringify(val) }); };
  const o = new Proxy({}, { get(_, p) {
    if (['to','be','have','and','a','an','that'].includes(p) && p !== 'a' && p !== 'an') return o;
    if (p === 'not') { neg = !neg; return o; }
    if (p === 'null') { chk(val === null, 'null'); return o; }
    if (p === 'empty') { chk(val.length === 0, 'kosong'); return o; }
    if (p === 'NaN') { chk(Number.isNaN(val), 'NaN'); return o; }
    return (...a) => {
      switch (p) {
        case 'eql': chk(JSON.stringify(val) === JSON.stringify(a[0]), 'eql ' + JSON.stringify(a[0])); break;
        case 'match': chk(a[0].test(val), 'match ' + a[0]); break;
        case 'a': case 'an': chk(typeof val === a[0], 'bertipe ' + a[0]); break;
        case 'oneOf': chk(a[0].includes(val), 'oneOf ' + JSON.stringify(a[0])); break;
        case 'lengthOf': chk(val.length === a[0], 'panjang ' + a[0]); break;
        case 'above': chk(val > a[0], '> ' + a[0]); break;
        case 'below': chk(val < a[0], '< ' + a[0]); break;
        default: throw new Error('assertion tidak didukung harness: ' + p);
      }
      return o;
    };
  } });
  return o;
}
let pass = 0, fail = 0; const failures = [];
async function runScript(lines, ctx) {
  let maxDelay = 0;
  const sandbox = { console: { log: (...a) => console.log('      [log]', ...a) }, setTimeout: (f, ms) => { maxDelay = Math.max(maxDelay, ms || 0); }, Date, Math, JSON, parseInt, String, Number, Array, Object, Error, RegExp, encodeURIComponent,
    pm: { environment: { name: envf.name, get: k => env[k], set: (k, v) => { env[k] = String(v); }, unset: k => { delete env[k]; } },
          variables: { set: (k, v) => { ctx.local[k] = String(v); }, get: k => ctx.local[k] },
          expect, test: (name, fn) => { try { fn(); pass++; console.log('      ok   ' + name); } catch (e) { fail++; failures.push(ctx.name + ' :: ' + name + ' :: ' + e.message); console.log('      FAIL ' + name + ' -> ' + e.message); } },
          response: ctx.res && { code: ctx.res.status, json: () => JSON.parse(ctx.res.text), headers: { get: k => ctx.res.headers.get(k) },
            to: { have: { status: n => { if (ctx.res.status !== n) throw new assert.AssertionError({ message: 'status ' + ctx.res.status + ' != ' + n }); } } } } } };
  vm.runInNewContext(lines.join('\n'), sandbox);
  if (maxDelay) await new Promise(r => setTimeout(r, maxDelay));
}
async function runItem(it, path) {
  const name = path + it.name; console.log('\n' + name); const ctx = { name, local: {}, res: null };
  const pre = (it.event || []).find(e => e.listen === 'prerequest'), tst = (it.event || []).find(e => e.listen === 'test');
  try { if (pre) await runScript(pre.script.exec, ctx); } catch (e) { fail++; failures.push(name + ' :: pre-request :: ' + e.message); console.log('      FAIL pre-request: ' + e.message); return; }
  const r = it.request, u = r.url;
  let q = (u.query || []).map(x => encodeURIComponent(sub(x.key, ctx.local)) + '=' + encodeURIComponent(sub(x.value, ctx.local)).replace(/%7B|%7D/g, '')).join('&');
  const target = sub(u.host[0], ctx.local) + '/' + u.path.map(p => sub(p, ctx.local)).join('/') + (q ? '?' + q : '');
  const headers = {}; (r.header || []).forEach(h => headers[sub(h.key, ctx.local)] = sub(h.value, ctx.local));
  const init = { method: r.method, headers }; if (r.body) init.body = sub(r.body.raw, ctx.local);
  console.log('   ' + r.method + ' ' + target);
  const res = await fetch(target, init); ctx.res = { status: res.status, headers: res.headers, text: await res.text() };
  console.log('   -> ' + res.status + (res.headers.get('x-cache') ? '  X-Cache=' + res.headers.get('x-cache') : ''));
  try { await runScript(tst.script.exec, ctx); } catch (e) { fail++; failures.push(name + ' :: script test :: ' + e.message); console.log('      FAIL script: ' + e.message); }
}
(async () => { const walk = async (items, path) => { for (const it of items) it.item ? await walk(it.item, path + it.name + ' / ') : await runItem(it, path); }; await walk(col.item, '');
  console.log('\n===== ' + pass + ' assertion lolos, ' + fail + ' gagal'); failures.forEach(f => console.log(' - ' + f)); process.exit(fail ? 1 : 0); })();
