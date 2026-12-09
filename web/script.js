
const $ = (s) => document.querySelector(s);
const MAX_BARS = 48;
let cfg = null, timer = null;
const history = [];     // true = allowed, false = blocked
history.push(...JSON.parse(sessionStorage.getItem('history') || '[]'));
const left = {};        // remaining quota per client, learned from response headers
let retryUntil = {};    // when each client may try again

const client = () => document.querySelector('input[name="who"]:checked').value;

async function loadStats() {
    try {
        const s = await (await fetch('/api/stats')).json();
        cfg = s;
        const total = s.allowed + s.blocked;
        $('#allowedN').textContent = s.allowed;
        $('#blockedN').textContent = s.blocked;
        $('#rateN').textContent = total ? Math.round((s.blocked / total) * 100) + '%' : '0%';
        $('#upN').textContent = s.uptime_seconds + 's';
        $('#of').textContent = 'of ' + s.limit;
        const how = s.algorithm === 'token'
            ? 'a bucket of ' + s.limit + ' tokens that refills fully every ' + s.window_seconds + ' seconds (token bucket)'
            : s.limit + ' requests every ' + s.window_seconds + ' seconds (fixed window)';
        $('#rule').innerHTML = 'Each client may make <b></b>.';
        $('#rule b').textContent = how;
        renderQuota();
    } catch (e) { /* server is probably stopped */ }
}

function renderQuota() {
    if (!cfg) return;
    const c = client();
    const n = c in left ? left[c] : cfg.limit;
    $('#left').textContent = n;
    const fill = $('#fill');
    fill.style.width = (n / cfg.limit * 100) + '%';
    fill.classList.toggle('empty', n === 0);
}

function renderStrip() {
    const strip = $('#strip');
    strip.replaceChildren();
    for (const ok of history) {
        const b = document.createElement('div');
        b.className = 'bar ' + (ok ? 'ok' : 'no');
        b.title = ok ? 'Allowed' : 'Blocked (429)';
        strip.appendChild(b);
    }
}

async function ping() {
    const c = client();
    let res;
    try { res = await fetch('/api/ping', { headers: { 'X-Client-ID': c } }); }
    catch (e) { $('#status').textContent = 'Could not reach the server.'; return; }

    left[c] = Number(res.headers.get('X-RateLimit-Remaining'));
    history.push(res.ok);
    if (history.length > MAX_BARS) history.shift();

    sessionStorage.setItem('history', JSON.stringify(history));

    const status = $('#status');
    if (res.ok) {
        status.className = '';
        status.textContent = 'Request allowed.';
    } else {
        const secs = Number(res.headers.get('Retry-After'));
        retryUntil[c] = Date.now() + secs * 1000;
        status.className = 'bad';
        status.textContent = 'Blocked with status 429. ' + c[0].toUpperCase() + c.slice(1) + ' can try again in about ' + secs + 's.';
    }
    renderStrip(); renderQuota();
}

$('#one').onclick = ping;
$('#burst').onclick = async () => { for (let i = 0; i < 10; i++) await ping(); };
$('#stream').onclick = (e) => {
    const on = e.currentTarget.getAttribute('aria-pressed') !== 'true';
    e.currentTarget.setAttribute('aria-pressed', on);
    e.currentTarget.textContent = on ? 'Stop streaming' : 'Stream 5 per second';
    if (on) timer = setInterval(ping, 200); else clearInterval(timer);
};
document.querySelectorAll('input[name="who"]').forEach((r) => r.onchange = renderQuota);

loadStats();
setInterval(loadStats, 1000);
