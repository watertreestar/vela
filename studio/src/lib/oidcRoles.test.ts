import { describe, expect, it } from "vitest";
import { roleFromJWT } from "./api";
import type { OIDCConfig } from "../types/vela";

function jwtWithClaims(claims: Record<string, unknown>): string {
  const encode = (value: Record<string, unknown>): string => window.btoa(JSON.stringify(value)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  return `${encode({ alg: "none", typ: "JWT" })}.${encode(claims)}.signature`;
}

const precedence = ["admin", "operator", "qa", "product", "viewer"];
const roleConfig: Partial<OIDCConfig> = {
  roleClaim: "groups",
  adminRole: "vela-admin",
  operatorRole: "vela-operator",
  qaRole: "vela-qa",
  productRole: "vela-product",
  viewerRole: "vela-viewer",
};

describe("OIDC five-role precedence", () => {
  it.each(precedence)("selects %s ahead of every lower role regardless of claim order", (role) => {
    const lowerRoles = precedence.slice(precedence.indexOf(role));
    for (const roles of [lowerRoles, [...lowerRoles].reverse()]) {
      expect(roleFromJWT(jwtWithClaims({ roles }), {})).toBe(role);
      expect(roleFromJWT(jwtWithClaims({ groups: roles.map((value) => `vela-${value}`) }), roleConfig)).toBe(role);
    }
  });

  it.each(precedence)("maps configured %s from comma and whitespace separated claims", (role) => {
    const groups = precedence.slice(precedence.indexOf(role)).reverse().map((value) => `vela-${value}`).join(", \t");
    expect(roleFromJWT(jwtWithClaims({ groups: `unrelated ${groups}` }), roleConfig)).toBe(role);
  });

  it("does not fall through to another claim or substring-match a configured role", () => {
    expect(roleFromJWT(jwtWithClaims({ roles: ["admin"], groups: ["vela-qa-extra", "vela-viewer"] }), roleConfig)).toBe("viewer");
    expect(roleFromJWT(jwtWithClaims({ roles: ["admin"] }), roleConfig)).toBe("");
    expect(roleFromJWT(jwtWithClaims({ groups: ["vela-product-extra"] }), roleConfig)).toBe("");
  });

  it("ignores non-string claim values while preserving exact trimmed roles", () => {
    expect(roleFromJWT(jwtWithClaims({ roles: [null, 7, { role: "admin" }, " product ", "viewer"] }), {})).toBe("product");
    expect(roleFromJWT(jwtWithClaims({ roles: { admin: true } }), {})).toBe("");
  });

  it.each(["", "not-a-token", "header.!.signature", "header.bnVsbA.signature"])("rejects malformed or absent role claims in %s", (token) => {
    expect(roleFromJWT(token, {})).toBe("");
  });
});
