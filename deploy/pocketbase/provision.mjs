#!/usr/bin/env node
// Idempotent PocketBase provisioning for OmniCinema (users rules + omnicinema_sync collection).
// Env: POCKETBASE_URL (default http://127.0.0.1:8095), POCKETBASE_ADMIN_EMAIL, POCKETBASE_ADMIN_PASSWORD.
// Optional: POCKETBASE_ADMIN_FILE (two lines: email, password) used when env vars are absent.
import { existsSync, readFileSync } from 'node:fs';

const base = (process.env.POCKETBASE_URL ?? 'http://127.0.0.1:8095').replace(/\/+$/, '');
let identity = process.env.POCKETBASE_ADMIN_EMAIL ?? '';
let password = process.env.POCKETBASE_ADMIN_PASSWORD ?? '';
if ((!identity || !password) && process.env.POCKETBASE_ADMIN_FILE && existsSync(process.env.POCKETBASE_ADMIN_FILE)) {
  const lines = readFileSync(process.env.POCKETBASE_ADMIN_FILE, 'utf8').split(/\r?\n/);
  identity = lines[0]?.trim() ?? '';
  password = lines[1]?.trim() ?? '';
}
if (!identity || !password) {
  console.error('provision: задайте POCKETBASE_ADMIN_EMAIL/POCKETBASE_ADMIN_PASSWORD или POCKETBASE_ADMIN_FILE');
  process.exit(2);
}

async function api(path, { method = 'GET', token, body } = {}) {
  const res = await fetch(base + path, {
    method,
    headers: {
      ...(body ? { 'Content-Type': 'application/json' } : {}),
      ...(token ? { Authorization: token } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  return { status: res.status, data };
}

const auth = await api('/api/collections/_superusers/auth-with-password', {
  method: 'POST',
  body: { identity, password },
});
if (auth.status !== 200) {
  console.error('provision: не удалось войти суперпользователем PocketBase', auth.status, auth.data);
  process.exit(1);
}
const token = auth.data.token;

const list = await api('/api/collections?perPage=100', { token });
if (list.status !== 200) {
  console.error('provision: список коллекций недоступен', list.status, list.data);
  process.exit(1);
}
const users = list.data.items.find((c) => c.name === 'users');
if (!users) {
  console.error('provision: встроенная коллекция users не найдена');
  process.exit(1);
}

const usersPatch = await api(`/api/collections/${users.id}`, {
  method: 'PATCH',
  token,
  body: {
    createRule: '',
    listRule: 'id = @request.auth.id',
    viewRule: 'id = @request.auth.id',
    updateRule: 'id = @request.auth.id',
    deleteRule: 'id = @request.auth.id',
  },
});
if (usersPatch.status !== 200) {
  console.error('provision: не удалось обновить правила users', usersPatch.status, usersPatch.data);
  process.exit(1);
}
console.log('provision: users rules OK (register=public, records=owner only)');

let sync = list.data.items.find((c) => c.name === 'omnicinema_sync');
if (!sync) {
  const created = await api('/api/collections', {
    method: 'POST',
    token,
    body: {
      name: 'omnicinema_sync',
      type: 'base',
      listRule: 'user = @request.auth.id',
      viewRule: 'user = @request.auth.id',
      createRule: 'user = @request.auth.id',
      updateRule: 'user = @request.auth.id',
      deleteRule: 'user = @request.auth.id',
      fields: [
        { name: 'user', type: 'relation', required: true, collectionId: users.id, cascadeDelete: true, maxSelect: 1 },
        { name: 'state', type: 'text', required: true },
        { name: 'updated_at', type: 'number', required: true },
      ],
    },
  });
  if (created.status !== 200) {
    console.error('provision: не удалось создать omnicinema_sync', created.status, created.data);
    process.exit(1);
  }
  sync = created.data;
  console.log('provision: создана коллекция omnicinema_sync', sync.id);
} else {
  console.log('provision: коллекция omnicinema_sync уже существует', sync.id);
}
console.log(
  'provision: поля =',
  sync.fields.map((f) => `${f.name}:${f.type}`).join(', '),
  '| правила =',
  JSON.stringify({ list: sync.listRule, create: sync.createRule, update: sync.updateRule, delete: sync.deleteRule }),
);
