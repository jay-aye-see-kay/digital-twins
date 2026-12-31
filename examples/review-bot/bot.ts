// A review bot to copy: a GitHub App that hears of a pull request by its webhook, and approves it,
// or asks for changes at each line that adds a TODO. Put your model where `judge` is. It needs
// nothing but Node 22.18 or later. Its tests, on GitHub's digital twin, are bot.test.ts.
import { createHmac, timingSafeEqual } from "node:crypto";
import { createServer, type Server } from "node:http";

export type Settings = {
  api: string; // https://api.github.com, or the twin's address
  token: string; // an installation token
  secret: string; // the webhook's
};

type File = { filename: string; patch?: string };
type Comment = { path: string; line: number; side: "RIGHT"; body: string };

/** The comments on the lines that a pull request adds. */
export function judge(files: File[]): Comment[] {
  const comments: Comment[] = [];
  for (const { filename, patch = "" } of files) {
    let line = 0;
    for (const text of patch.split("\n")) {
      const hunk = /^@@ -\S+ \+(\d+)/.exec(text);
      if (hunk) line = Number(hunk[1]) - 1;
      else if (!text.startsWith("-")) line++;
      if (text.startsWith("+") && text.includes("TODO"))
        comments.push({
          path: filename,
          line,
          side: "RIGHT",
          body: "Do this first, or open an issue.",
        });
    }
  }
  return comments;
}

export function bot({ api, token, secret }: Settings): Server {
  async function github<T>(method: string, path: string, body?: object): Promise<T> {
    for (let tries = 1; ; tries++) {
      const answer = await fetch(api + path, {
        method,
        headers: { authorization: `Bearer ${token}`, accept: "application/vnd.github+json" },
        body: body && JSON.stringify(body),
      });
      if (answer.ok) return (await answer.json()) as T;
      // GitHub has hiccups. A write may have been done all the same, so only a read is tried again.
      if (method !== "GET" || answer.status < 500 || tries === 3)
        throw new Error(`${method} ${path}: ${answer.status} ${await answer.text()}`);
    }
  }

  async function review(repo: string, number: number, head: string): Promise<void> {
    const pull = `/repos/${repo}/pulls/${number}`;
    // GitHub may send a webhook twice, and one commit needs one review.
    const reviews = await github<{ commit_id: string; user: { type: string } }[]>(
      "GET",
      `${pull}/reviews?per_page=100`,
    );
    if (reviews.some((r) => r.user.type === "Bot" && r.commit_id === head)) return;
    const comments = judge(await github<File[]>("GET", `${pull}/files?per_page=100`));
    await github("POST", `${pull}/reviews`, {
      commit_id: head,
      event: comments.length > 0 ? "REQUEST_CHANGES" : "APPROVE",
      body: comments.length > 0 ? `${comments.length} to do.` : "Nothing left to do.",
      comments,
    });
  }

  return createServer(async (request, answer) => {
    const chunks: Buffer[] = [];
    for await (const chunk of request) chunks.push(chunk);
    const body = Buffer.concat(chunks);
    const signed = Buffer.from(String(request.headers["x-hub-signature-256"]));
    const want = Buffer.from("sha256=" + createHmac("sha256", secret).update(body).digest("hex"));
    if (signed.length !== want.length || !timingSafeEqual(signed, want)) {
      answer.writeHead(401).end();
      return;
    }
    const event = JSON.parse(body.toString());
    try {
      if (
        request.headers["x-github-event"] === "pull_request" &&
        ["opened", "synchronize"].includes(event.action)
      )
        await review(event.repository.full_name, event.number, event.pull_request.head.sha);
      answer.writeHead(204).end();
    } catch (error) {
      answer.writeHead(500).end(String(error));
    }
  });
}
