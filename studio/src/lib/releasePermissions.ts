import type { AuthState } from "../types/vela";

export type ReleasePermission = "create" | "productNotes" | "engineeringNotes" | "qualify" | "bind" | "drift" | "repackage" | "publish" | "cancel" | "policy" | "rollback";
const allowedRoles: Record<ReleasePermission, readonly string[]> = {
  create: ["admin", "operator", "qa"],
  productNotes: ["admin", "product"],
  engineeringNotes: ["admin", "operator"],
  qualify: ["admin", "qa"],
  bind: ["admin", "qa"],
  drift: ["admin", "operator"],
  repackage: ["admin", "operator", "qa"],
  publish: ["admin", "operator", "qa"],
  cancel: ["admin", "operator", "qa"],
  policy: ["admin"],
  rollback: ["admin"],
};
// This is a presentation hint only. The API remains the authority for identity,
// authorization, revision checks and stable separation of duties.
export function canReleaseAction(auth: AuthState, action: ReleasePermission, channel?: string): boolean {
  if (!auth.token) return true;
  if (action === "publish" && channel === "stable") return auth.role === "admin";
  return allowedRoles[action].includes(auth.role);
}
