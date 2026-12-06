'use strict';

// Starts a real ClavAI guild audit API with a stand-in Discord client, for the
// companion's end-to-end test. Not shipped. Run by e2e_test.go:
//   CLAVAI_DIR=/path/to/ClavAI go test -run EndToEnd
// A small control server lets the test press the card's buttons.

const path = require('node:path');
const http = require('node:http');
const fs = require('node:fs');

const dir = process.env.CLAVAI_DIR;
const api = require(path.join(dir, 'src/guild-audit-api'));
const enroll = require(path.join(dir, 'src/companion-enrollment'));
const optional = name => { try { return require(path.join(dir, 'src', name)); } catch { return null; } };
const members = optional('member-keys');
const bridge = optional('addon-bridge');

const posts = [];
const channel = {
  id: process.env.COMPANION_ENROLLMENT_CHANNEL_ID || enroll.DEFAULT_CHANNEL_ID,
  async send(message) {
    const id = `m${posts.length + 1}`;
    const posted = { id, url: `https://discord.test/${id}`, message, edit: async next => { posted.message = { ...posted.message, ...next }; } };
    posts.push(posted);
    return posted;
  },
  messages: { fetch: async id => posts.find(p => p.id === id) },
};
const discord = { channels: { fetch: async id => (id === channel.id ? channel : null) } };
const admin = { id: '42', tag: 'Admin' };

console.log = console.warn = console.error = (...a) => process.stderr.write(a.join(' ') + '\n');
const server = api.start(discord);

function one(filter) {
  const list = Object.values(enroll.loadStore().devices).filter(filter);
  if (list.length !== 1) throw new Error(`expected one matching PC, found ${list.length}`);
  return list[0];
}

const control = http.createServer(async (req, res) => {
  try {
    let out;
    if (req.url === '/approve') out = await enroll.approve(one(d => d.status === 'pending').deviceId, admin);
    else if (req.url === '/revoke') out = await enroll.revoke(one(d => d.status === 'approved').deviceId, admin);
    else if (req.url === '/unblock') out = await enroll.unblock(one(d => d.blocked).deviceId, admin);
    else if (req.url === '/state') {
      const read = f => { try { return JSON.parse(fs.readFileSync(f, 'utf8')); } catch { return null; } };
      const audit = read(process.env.GUILD_AUDIT_DATA_PATH) || {};
      const bank = read(process.env.GUILD_BANK_DATA_PATH) || {};
      out = {
        devices: Object.values(enroll.loadStore().devices).map(d => ({ status: d.status, blocked: d.blocked, deviceName: d.deviceName, characters: d.characters, guilds: d.guilds, label: d.label })),
        cards: posts.length,
        lastCard: posts.length ? posts[posts.length - 1].message.embeds[0].data : null,
        events: (audit.events || []).map(e => e.eventId),
        snapshots: (audit.rosterSnapshots || []).length,
        bankTransactions: (bank.transactions || []).length,
        members: members ? Object.values(members.loadStore().devices).map(d => ({ status: d.status, characters: d.claimed || [] })) : [],
        roster: members && members.loadStore().roster ? members.loadStore().roster.count : 0,
        latest: members && members.latestRoster ? members.latestRoster() : null,
        addonActions: bridge ? Object.fromEntries(Object.entries(bridge.loadDb().actions || {}).map(([id, a]) => [id, { status: a.status, rankIndex: a.payload?.rankIndex ?? null }])) : {},
      };
    } else { res.writeHead(404); return res.end(); }
    if (out && out.error) throw new Error(out.error);
    res.writeHead(200, { 'content-type': 'application/json' });
    res.end(JSON.stringify(out || { ok: true }));
  } catch (error) {
    res.writeHead(500);
    res.end(String(error.message));
  }
});

server.once('listening', () => control.listen(0, '127.0.0.1', () => {
  process.stdout.write(`READY ${server.address().port} ${control.address().port}\n`);
}));
