import { expect, type Page, test } from "@playwright/test";

const workspace = {
  id: "workspace-e2e",
  name: "Session test",
  agent_id: "codex",
  agent_type: "codex",
  api_key_configured: true,
  configuration_version: 1,
  created_at: 1,
  updated_at: 1,
};
const session = (id: string, extra = {}) => ({
  id,
  workspace_id: workspace.id,
  agent_id: "codex",
  agent_type: "codex",
  title: id,
  status: "active",
  chat_status: "human",
  context_version: 1,
  created_at: 1,
  updated_at: 1,
  ...extra,
});
const message = (text: string) => ({
  id: text,
  role: "assistant",
  turn_id: "turn",
  content_json: JSON.stringify([{ type: "text", text }]),
  sequence: 1,
  created_at: 1,
});
async function mock(
  page: Page,
  sessions = [session("first"), session("second")],
) {
  await page.route("**/api/v1/workspaces/*/permissions", (r) =>
    r.fulfill({ json: { can_read: true, can_edit: true } }),
  );
  await page.route("**/api/v1/workspaces/*/agent-metadata", (r) =>
    r.fulfill({ status: 403, json: { error: "Not part of session fixture" } }),
  );
  await page.route("**/api/auth/wecom/enabled", (r) =>
    r.fulfill({ json: { enabled: false } }),
  );
  await page.addInitScript(() => localStorage.setItem("tos-language", "en-US"));
  await page.route("**/api/auth/me", (r) =>
    r.fulfill({
      json: {
        id: "user",
        username: "user",
        role: "user",
        auth_source: "password",
      },
    }),
  );
  await page.route("**/api/v1/workspaces", (r) =>
    r.fulfill({ json: { workspaces: [workspace] } }),
  );
  await page.route("**/api/chat/sessions?workspace_id=*", (r) =>
    r.fulfill({ json: { sessions } }),
  );
  await page.route("**/api/chat/sessions/*/messages", (r) =>
    r.fulfill({
      json: {
        messages: [
          message(
            r.request().url().includes("/first/")
              ? "First history"
              : "Second history",
          ),
        ],
      },
    }),
  );
  await page.route("**/api/chat/sessions/*/requests*", (r) =>
    r.fulfill({ json: { requests: [] } }),
  );
  await page.route("**/api/chat/sessions/*/events*", (r) =>
    r.fulfill({
      contentType: "text/event-stream",
      body: "event: ready\ndata: {}\n\n",
    }),
  );
}
const go = async (page: Page) => {
  await page.goto("/w/" + workspace.id);
  await expect(page.getByTestId("chat-messages")).toContainText(
    "First history",
  );
};
test("refresh restores history, failed send retains draft, and switch isolates drafts", async ({
  page,
}) => {
  await mock(page);
  await page.route("**/api/chat/sessions/first/turns", (r) =>
    r.fulfill({ status: 409, json: { error: "Paused by server" } }),
  );
  await go(page);
  const input = page.getByRole("textbox", {
    name: "Message Codex",
    exact: true,
  });
  await input.fill("Keep my rejected draft");
  await page.getByRole("button", { name: "Send message", exact: true }).click();
  await expect(input).toHaveValue("Keep my rejected draft");
  await expect(
    page.getByText("Paused by server", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "second Codex", exact: true }).click();
  await expect(input).toHaveValue("");
  await expect(page.getByTestId("chat-messages")).toContainText(
    "Second history",
  );
  await page.getByRole("button", { name: "first Codex", exact: true }).click();
  await expect(input).toHaveValue("Keep my rejected draft");
  await page.reload();
  await expect(page.getByTestId("chat-messages")).toContainText(
    "First history",
  );
  await expect(input).toHaveValue("");
});
test("fast switch rejects late history and does not interrupt the background execution", async ({
  page,
}) => {
  await mock(page);
  let interrupts = 0;
  let resolve!: (v?: unknown) => void;
  const release = new Promise((r) => {
    resolve = r;
  });
  await page.route("**/api/chat/sessions/first/interrupt", (r) => {
    interrupts++;
    return r.fulfill({ json: {} });
  });
  await go(page);
  await page.route("**/api/chat/sessions/first/messages", async (r) => {
    await release;
    await r
      .fulfill({ json: { messages: [message("Obsolete history")] } })
      .catch(() => {});
  });
  await page.getByRole("button", { name: "second Codex", exact: true }).click();
  await page.getByRole("button", { name: "first Codex", exact: true }).click();
  await page.getByRole("button", { name: "second Codex", exact: true }).click();
  resolve();
  await expect(page.getByTestId("chat-messages")).toContainText(
    "Second history",
  );
  await expect(page.getByTestId("chat-messages")).not.toContainText(
    "Obsolete history",
  );
  expect(interrupts).toBe(0);
});
test("external turn arrives by session events and refreshes without resubmission", async ({
  page,
}) => {
  await mock(page);
  let completed = false;
  let sends = 0;
  await page.route("**/api/chat/sessions/first/messages", (r) =>
    r.fulfill({
      json: {
        messages: [
          message(completed ? "External turn result" : "First history"),
        ],
      },
    }),
  );
  await page.route("**/api/chat/sessions/first/turns", (r) => {
    sends++;
    return r.fulfill({ json: {} });
  });
  await go(page);
  await page.route("**/api/chat/sessions/first/events*", (r) => {
    completed = true;
    return r.fulfill({
      contentType: "text/event-stream",
      body: 'id: 1\ndata: {"type":"turn.started"}\n\nid: 2\ndata: {"type":"turn.completed"}\n\n',
    });
  });
  await expect(page.getByTestId("chat-messages")).toContainText(
    "External turn result",
  );
  expect(sends).toBe(0);
});
test("paused session resumes using its epoch and does not replay a message", async ({
  page,
}) => {
  let paused = true;
  await mock(page, [
    session("first", { runtime_status: "paused", execution_epoch: 3 }),
  ]);
  await page.route("**/api/chat/sessions?workspace_id=*", (r) =>
    r.fulfill({
      json: {
        sessions: [
          session("first", {
            runtime_status: paused ? "paused" : "ready",
            execution_epoch: 3,
          }),
        ],
      },
    }),
  );
  await page.route("**/api/v1/sessions/first/resume", (r) => {
    expect(r.request().postDataJSON()).toMatchObject({
      expected_epoch: 3,
      operation_id: expect.any(String),
    });
    paused = false;
    return r.fulfill({ json: {} });
  });
  await go(page);
  await page
    .getByRole("button", { name: "Resume session", exact: true })
    .click();
  await expect(
    page.getByRole("textbox", { name: "Message Codex", exact: true }),
  ).toBeVisible();
});
test("403 stops reconnecting and 401 navigates to login", async ({ page }) => {
  await mock(page);
  let requests = 0;
  await page.route("**/api/chat/sessions/first/events*", (r) => {
    requests++;
    return r.fulfill({ status: 403, json: { error: "Access denied" } });
  });
  await go(page);
  await expect(page.getByText("Access denied", { exact: true })).toBeVisible();
  await page.waitForTimeout(800);
  expect(requests).toBe(1);
  await page.route("**/api/chat/sessions/second/messages", (r) =>
    r.fulfill({ status: 401, json: { error: "Expired" } }),
  );
  await page.getByRole("button", { name: "second Codex", exact: true }).click();
  await expect(page).toHaveURL(/\/login/);
});
test("logout removes private history and signing back in cannot restore the old draft", async ({
  page,
}) => {
  await mock(page);
  await go(page);
  await page
    .getByRole("textbox", { name: "Message Codex", exact: true })
    .fill("Private draft");
  await page.route("**/self-service/logout/browser?*", (r) =>
    r.fulfill({
      json: {
        logout_url: "http://127.0.0.1:5186/self-service/logout?token=fixture",
      },
    }),
  );
  await page.route("**/self-service/logout?token=fixture", (r) =>
    r.fulfill({ status: 302, headers: { location: "/login" }, body: "" }),
  );
  await page.route("**/api/auth/me", (r) =>
    r.fulfill({ status: 401, json: { error: "signed out" } }),
  );
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(page).toHaveURL(/\/login/);
  await expect(page.getByTestId("chat-messages")).toHaveCount(0);
  await page.route("**/api/auth/me", (r) =>
    r.fulfill({
      json: {
        id: "new-user",
        username: "new-user",
        role: "user",
        auth_source: "password",
      },
    }),
  );
  await go(page);
  await expect(
    page.getByRole("textbox", { name: "Message Codex", exact: true }),
  ).toHaveValue("");
});
test("shared tool transcript stays within desktop and mobile slot widths", async ({
  page,
}) => {
  await mock(page);
  await page.route("**/api/chat/sessions/first/messages", (r) =>
    r.fulfill({
      json: {
        messages: [
          {
            ...message("tool"),
            role: "tool",
            content_json: JSON.stringify({
              item_id: "tool",
              status: "completed",
              content: [
                { type: "tool_call", name: "Read project instructions" },
                { type: "tool_result", output: "LongToolOutput".repeat(45) },
              ],
            }),
          },
        ],
      },
    }),
  );
  await page.goto("/w/" + workspace.id);
  await expect(
    page.getByText("Read project instructions", { exact: true }),
  ).toBeVisible();
  await expect(page.getByTestId("tool-content").first()).toContainText(
    "Completed",
  );
  await page.screenshot({
    path: "e2e/test-results/session/shared-session-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId("slot-slot-c")).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  await page.screenshot({
    path: "e2e/test-results/session/shared-session-mobile.png",
    fullPage: true,
  });
});
