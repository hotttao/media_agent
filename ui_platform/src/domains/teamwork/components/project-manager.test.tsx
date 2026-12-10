import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import * as api from "../lib/client";
import type { Project } from "../types";
import { ProjectManager } from "./project-manager";

vi.mock("react-i18next", () => {
  const t = (k: string) => k;
  return { useTranslation: () => ({ t }) };
});
vi.mock("../lib/client", () => ({
  listProjects: vi.fn(),
  getProject: vi.fn(),
  listRuns: vi.fn(),
  candidates: vi.fn(),
  putMember: vi.fn(),
  updateProject: vi.fn(),
  createProject: vi.fn(),
}));
const p = {
  id: "p",
  owner_user_id: "owner",
  name: "Review",
  description: "first brief",
  state: "active",
  version: 1,
  shared_enabled: true,
  resource_state: "needs_consent",
  members: [
    {
      id: "m",
      workspace_id: "receiver",
      state: "active",
      mount_consent: false,
    },
  ],
} as Project;
const props = {
  principal: "owner",
  workspaces: [],
  projectID: "p",
  runID: "",
  selectProject: vi.fn(),
  selectRun: vi.fn(),
  renderRun: () => null,
};
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listProjects).mockResolvedValue([p]);
  vi.mocked(api.getProject).mockResolvedValue(p);
  vi.mocked(api.listRuns).mockResolvedValue({ items: [], next: "" });
  vi.mocked(api.candidates).mockResolvedValue({ items: [], next: "" });
});
afterEach(() => cleanup());
it("keeps membership and mount consent independent, preserves a stale edit for explicit reload", async () => {
  vi.mocked(api.putMember).mockResolvedValue({ ...p, version: 2 });
  render(<ProjectManager {...props} />);
  await screen.findByRole("button", { name: "teamwork.allowMount" });
  fireEvent.change(screen.getByLabelText("teamwork.brief"), {
    target: { value: "local draft" },
  });
  fireEvent.click(screen.getByRole("button", { name: "teamwork.allowMount" }));
  await waitFor(() =>
    expect(api.putMember).toHaveBeenCalledWith(
      expect.objectContaining({ version: 1 }),
      { workspace_id: "receiver", mount_consent: "allow" },
    ),
  );
  const current = { ...p, version: 2, description: "someone else's edit" };
  vi.mocked(api.getProject).mockResolvedValue(current);
  vi.mocked(api.updateProject).mockRejectedValue(
    Object.assign(new Error("conflict"), { status: 409 }),
  );
  fireEvent.click(screen.getByRole("button", { name: "teamwork.save" }));
  await screen.findByRole("alert");
  expect(api.updateProject).toHaveBeenCalledWith(
    expect.anything(),
    expect.objectContaining({
      description: "local draft",
      expected_version: 1,
    }),
  );
  expect(
    (screen.getByLabelText("teamwork.brief") as HTMLTextAreaElement).value,
  ).toBe("local draft");
  expect(
    (screen.getByRole("button", { name: "teamwork.save" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
  fireEvent.click(
    screen.getByRole("button", { name: "teamwork.reloadEditor" }),
  );
  expect(
    (screen.getByLabelText("teamwork.brief") as HTMLTextAreaElement).value,
  ).toBe("someone else's edit");
});
it("drops a delayed previous project's response after selection changes", async () => {
  let resolve!: (v: Project) => void;
  vi.mocked(api.getProject).mockImplementation((id) =>
    id === "p"
      ? new Promise((r) => {
          resolve = r;
        })
      : Promise.resolve({ ...p, id: "second", name: "Second" }),
  );
  const view = render(<ProjectManager {...props} />);
  await waitFor(() =>
    expect(api.getProject).toHaveBeenCalledWith("p", expect.anything()),
  );
  view.rerender(<ProjectManager {...props} projectID="second" />);
  await screen.findByRole("heading", { name: "Second" });
  resolve(p);
  await new Promise((r) => setTimeout(r, 0));
  expect(screen.queryByRole("heading", { name: "Review" })).toBeNull();
});

it("starts a new creation operation after success but preserves its key after an unknown result", async () => {
  vi.mocked(api.createProject)
    .mockRejectedValueOnce(new Error("response lost"))
    .mockResolvedValue(p);
  render(
    <ProjectManager
      {...props}
      workspaces={[{ id: "coordinator", name: "Coordinator" }]}
    />,
  );
  await screen.findByRole("heading", { name: "Review" });
  fireEvent.click(screen.getByRole("button", { name: "teamwork.newProject" }));
  const form = () => {
    const element = screen
      .getByRole("heading", { name: "teamwork.newProject" })
      .closest("form");
    if (!element) throw new Error("creation form missing");
    return within(element);
  };
  fireEvent.change(form().getByLabelText("teamwork.coordinator"), {
    target: { value: "coordinator" },
  });
  fireEvent.change(form().getByLabelText("teamwork.name"), {
    target: { value: "same payload" },
  });
  fireEvent.click(form().getByRole("button", { name: "teamwork.create" }));
  await screen.findByRole("alert");
  fireEvent.click(form().getByRole("button", { name: "teamwork.create" }));
  await waitFor(() => expect(api.createProject).toHaveBeenCalledTimes(2));
  await waitFor(() =>
    expect(
      screen.queryByRole("heading", { name: "teamwork.newProject" }),
    ).toBeNull(),
  );
  expect(vi.mocked(api.createProject).mock.calls[0][0].request_key).toBe(
    vi.mocked(api.createProject).mock.calls[1][0].request_key,
  );
  fireEvent.click(screen.getByRole("button", { name: "teamwork.newProject" }));
  fireEvent.click(form().getByRole("button", { name: "teamwork.create" }));
  await waitFor(() => expect(api.createProject).toHaveBeenCalledTimes(3));
  expect(vi.mocked(api.createProject).mock.calls[2][0].request_key).not.toBe(
    vi.mocked(api.createProject).mock.calls[1][0].request_key,
  );
});
