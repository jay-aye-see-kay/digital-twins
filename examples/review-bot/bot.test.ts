// The bot's tests, on a twin of GitHub's that has nothing in it yet:
//
//   go run ./cmd/github-twin                  # or the released binary, or the image
//   node --test examples/review-bot/bot.test.ts
//
// A script sets a world up, once, and takes a snapshot of it, and each test starts from that.
import assert from "node:assert/strict";
import type { AddressInfo } from "node:net";
import { after, before, beforeEach, test } from "node:test";
import { bot } from "./bot.ts";

const twin = process.env.TWIN ?? "http://localhost:8080";
const secret = "not-a-secret";
const server = bot({ api: twin, token: "critic-token", secret });
let world: ArrayBuffer;

async function call(method: string, path: string, body?: object, token?: string): Promise<any> {
  const answer = await fetch(twin + path, {
    method,
    headers: token ? { authorization: `Bearer ${token}` } : {},
    body: body && JSON.stringify(body),
  });
  const text = await answer.text();
  assert.ok(answer.ok, `${method} ${path}: ${answer.status} ${text}`);
  return text && JSON.parse(text);
}

/** What GitHub's API can't be asked for, or not so easily. */
const control = (method: string, path: string, body?: object) =>
  call(method, `/__control/${path}`, body);

/** Ada pushes a commit to her branch, which begins at main. */
const push = (files: Record<string, string>, from?: "main") =>
  control("POST", "repos/initech/web/push", {
    as: "ada",
    branch: "fix",
    from,
    commits: [{ message: "Change it", files }],
  });

const open = async (files: Record<string, string>) => {
  await push(files, "main");
  await call(
    "POST",
    "/repos/initech/web/pulls",
    { title: "Change it", head: "fix", base: "main" },
    "ada-token",
  );
};

/** Has the bot hear of what happened. It is done with it all once this returns. */
const deliver = () => control("POST", "webhooks/deliver");

const reviews = async () =>
  (await call("GET", "/repos/initech/web/pulls/1/reviews", undefined, "ada-token")).map(
    (r: any) => `${r.user.login} ${r.state}`,
  );

before(async () => {
  await new Promise<void>((listening) => server.listen(0, "127.0.0.1", listening));
  const { port } = server.address() as AddressInfo;

  await control("PUT", "users/ada", {
    name: "Ada",
    tokens: { "ada-token": { scopes: ["repo", "admin:org"] } },
  });
  await control("PUT", "orgs/initech", { owner: "ada" });
  await call("POST", "/orgs/initech/repos", { name: "web", auto_init: true }, "ada-token");
  await control("PUT", "apps/critic", {
    owner: "initech",
    name: "Critic",
    external_url: "https://critic.test",
    permissions: { metadata: "read", contents: "write", pull_requests: "write" },
    events: ["pull_request"],
    webhook: { url: `http://127.0.0.1:${port}/`, content_type: "json", secret },
  });
  await control("PUT", "apps/critic/installations/initech", { tokens: { "critic-token": {} } });
  await deliver(); // the ping
  world = await (await fetch(`${twin}/__control/snapshot`)).arrayBuffer();
});

beforeEach(async () => {
  const restored = await fetch(`${twin}/__control/snapshot`, { method: "PUT", body: world });
  assert.equal(restored.status, 200, await restored.text());
});

after(() => server.close());

test("approves what is done", async () => {
  await open({ "src/a.ts": "let a = 1\n" });
  await deliver();
  assert.deepEqual(await reviews(), ["critic[bot] APPROVED"]);
});

test("asks for changes at a TODO, and approves once it is done", async () => {
  await open({ "src/a.ts": "let a = 1\nlet b = 2 // TODO: three\n" });
  await deliver();
  assert.deepEqual(await reviews(), ["critic[bot] CHANGES_REQUESTED"]);
  const [comment] = await call(
    "GET",
    "/repos/initech/web/pulls/1/comments",
    undefined,
    "ada-token",
  );
  assert.deepEqual([comment.path, comment.line], ["src/a.ts", 2]);

  await push({ "src/a.ts": "let a = 1\nlet b = 3\n" });
  await deliver();
  assert.deepEqual(await reviews(), ["critic[bot] CHANGES_REQUESTED", "critic[bot] APPROVED"]);
});

test("gets over a hiccup of GitHub's, and reviews once though it hears twice", async () => {
  await control("POST", "faults", {
    method: "GET",
    path: "/repos/initech/web/pulls/1/files",
    times: 2,
    effect: "bad_gateway",
  });
  await control("POST", "faults", { webhook: { event: "pull_request" }, effect: "duplicate" });
  await open({ "src/a.ts": "let a = 1\n" });
  const { delivered } = await deliver();
  assert.equal(delivered.length, 2);
  assert.deepEqual(await reviews(), ["critic[bot] APPROVED"]);
});
