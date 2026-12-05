import { describe, expect, it } from "vitest";
import { canReleaseAction, type ReleasePermission } from "./releasePermissions";

const actions: ReleasePermission[] = ["create", "productNotes", "engineeringNotes", "qualify", "bind", "drift", "repackage", "publish", "cancel", "policy", "rollback"];
const matrix: { role: string; allowed: ReleasePermission[] }[] = [
  { role: "admin", allowed: actions },
  { role: "operator", allowed: ["create", "engineeringNotes", "drift", "repackage", "publish", "cancel"] },
  { role: "qa", allowed: ["create", "qualify", "bind", "repackage", "publish", "cancel"] },
  { role: "product", allowed: ["productNotes"] },
  { role: "viewer", allowed: [] },
  { role: "runner", allowed: [] },
  { role: "unknown", allowed: [] },
];

describe("release action permissions", () => {
  it.each(matrix)("checks every action independently for $role", ({ role, allowed }) => {
    for (const channel of ["beta", "rc"]) {
      for (const action of actions) {
        expect({ role, action, channel, permitted: canReleaseAction({ token: "authenticated", role }, action, channel) })
          .toEqual({ role, action, channel, permitted: allowed.includes(action) });
      }
    }
  });

  it.each(matrix)("reserves stable publishing for admin, not $role by inheritance", ({ role }) => {
    expect(canReleaseAction({ token: "authenticated", role }, "publish", "stable")).toBe(role === "admin");
  });

  it("applies the same action boundaries without a selected release channel", () => {
    for (const { role, allowed } of matrix) {
      for (const action of actions) {
        expect(canReleaseAction({ token: "authenticated", role }, action)).toBe(allowed.includes(action));
      }
    }
  });

  it("retains system-admin presentation when authentication is disabled", () => {
    for (const action of actions) {
      expect(canReleaseAction({ token: "", role: "viewer" }, action, "stable")).toBe(true);
    }
  });
});
