// Same-origin HTTP API client for the Spixr headless server.
const JSON_HEADERS = { 'Content-Type': 'application/json' };
async function readErrorMessage(res, fallback) {
    try {
        const data = (await res.json());
        if (typeof data.error === 'string' && data.error.length > 0)
            return data.error;
    }
    catch {
        // Body was not JSON; use the fallback.
    }
    return fallback;
}
export async function exchangeToken(token) {
    let res;
    try {
        res = await fetch('/api/auth', {
            method: 'POST',
            credentials: 'same-origin',
            cache: 'no-store',
            headers: JSON_HEADERS,
            body: JSON.stringify({ token }),
        });
    }
    catch {
        return { kind: 'network' };
    }
    if (res.ok)
        return { kind: 'ok' };
    if (res.status === 401)
        return { kind: 'invalid' };
    return {
        kind: 'error',
        status: res.status,
        message: await readErrorMessage(res, `Sign-in failed (${res.status})`),
    };
}
export async function getSession(sid) {
    let res;
    try {
        res = await fetch(`/api/sessions/${encodeURIComponent(sid)}`, {
            credentials: 'same-origin',
            cache: 'no-store',
        });
    }
    catch {
        return { kind: 'network' };
    }
    if (res.status === 401)
        return { kind: 'unauthorized' };
    if (res.status === 404)
        return { kind: 'missing' };
    if (!res.ok) {
        return {
            kind: 'error',
            status: res.status,
            message: await readErrorMessage(res, `Request failed (${res.status})`),
        };
    }
    try {
        return { kind: 'ok', state: (await res.json()) };
    }
    catch {
        return { kind: 'error', status: res.status, message: 'Invalid server response' };
    }
}
export async function createSession() {
    let res;
    try {
        res = await fetch('/api/sessions', {
            method: 'POST',
            credentials: 'same-origin',
            cache: 'no-store',
            headers: JSON_HEADERS,
            body: '{}',
        });
    }
    catch {
        return { kind: 'network' };
    }
    if (res.status === 401)
        return { kind: 'unauthorized' };
    if (res.status === 404)
        return { kind: 'missing' };
    if (!res.ok) {
        return {
            kind: 'error',
            status: res.status,
            message: await readErrorMessage(res, `Could not start a session (${res.status})`),
        };
    }
    try {
        return { kind: 'ok', state: (await res.json()) };
    }
    catch {
        return { kind: 'error', status: res.status, message: 'Invalid server response' };
    }
}
export async function postAction(sid, body) {
    let res;
    try {
        res = await fetch(`/api/sessions/${encodeURIComponent(sid)}/actions`, {
            method: 'POST',
            credentials: 'same-origin',
            cache: 'no-store',
            headers: JSON_HEADERS,
            body: JSON.stringify(body),
        });
    }
    catch {
        return { kind: 'network' };
    }
    if (res.status === 401)
        return { kind: 'unauthorized' };
    if (res.status === 404)
        return { kind: 'missing' };
    if (res.status === 400) {
        return { kind: 'bad-request', error: await readErrorMessage(res, 'Invalid request') };
    }
    if (!res.ok) {
        return {
            kind: 'error',
            status: res.status,
            message: await readErrorMessage(res, `Request failed (${res.status})`),
        };
    }
    try {
        return { kind: 'ok', state: (await res.json()) };
    }
    catch {
        return { kind: 'error', status: res.status, message: 'Invalid server response' };
    }
}
export async function getSuggestions(sid, input) {
    let res;
    try {
        res = await fetch(`/api/sessions/${encodeURIComponent(sid)}/suggestions?input=${encodeURIComponent(input)}`, { credentials: 'same-origin', cache: 'no-store' });
    }
    catch {
        return { kind: 'network' };
    }
    if (res.status === 401)
        return { kind: 'unauthorized' };
    if (res.status === 404)
        return { kind: 'missing' };
    if (!res.ok) {
        return {
            kind: 'error',
            status: res.status,
            message: await readErrorMessage(res, `Request failed (${res.status})`),
        };
    }
    try {
        const data = (await res.json());
        const list = Array.isArray(data.suggestions) ? data.suggestions : [];
        return { kind: 'ok', suggestions: list };
    }
    catch {
        return { kind: 'error', status: res.status, message: 'Invalid server response' };
    }
}
const SESSION_KEY = 'spixr.session';
export function loadStoredSession() {
    try {
        const value = sessionStorage.getItem(SESSION_KEY);
        return value && value.length > 0 ? value : null;
    }
    catch {
        return null;
    }
}
export function storeSession(sid) {
    try {
        sessionStorage.setItem(SESSION_KEY, sid);
    }
    catch {
        // Storage may be unavailable (private mode, quota); the session still works.
    }
}
export function clearStoredSession() {
    try {
        sessionStorage.removeItem(SESSION_KEY);
    }
    catch {
        // Ignore storage failures.
    }
}
