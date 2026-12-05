import { request } from "./api";
import { translateError } from "./i18n";
import type { ErrorLike } from "./i18n";

export interface OCIRegistry {
  id: string;
  name: string;
  driver: "harbor" | "zot" | "registry-v2" | "nexus" | "gitlab";
  endpoint: string;
  insecure: boolean;
  authMode: "anonymous" | "basic" | "bearer-robot";
  username?: string;
  secretRef?: string;
  allowedRepositories: string[];
  allowedTokenRealmOrigins?: string[];
  updatedAt?: string;
  enabled: boolean;
}
export interface OCITagPage { repository: string; tags: string[]; next?: string }
export function listOCIRegistries(): Promise<{ items: OCIRegistry[] }> { return request("/api/oci-registries"); }
export function getOCIRegistry(id: string): Promise<OCIRegistry> { return request(`/api/oci-registries/${encodeURIComponent(id)}`); }
export function createOCIRegistry(input: OCIRegistry): Promise<OCIRegistry> { return request("/api/oci-registries", { method: "POST", body: JSON.stringify(input) }); }
export function updateOCIRegistry(id: string, input: OCIRegistry): Promise<OCIRegistry> { return request(`/api/oci-registries/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(input) }); }
export function deleteOCIRegistry(id: string): Promise<unknown> { return request(`/api/oci-registries/${encodeURIComponent(id)}`, { method: "DELETE" }); }
export function testOCIRegistry(id: string): Promise<{ status: string; checkedAt: string }> { return request(`/api/oci-registries/${encodeURIComponent(id)}/test`, { method: "POST" }); }
export function listOCIRegistryTags(id: string, repository: string, last?: string): Promise<OCITagPage> {
  const query = new URLSearchParams({ repository });
  if (last) query.set("last", last);
  return request(`/api/oci-registries/${encodeURIComponent(id)}/tags?${query}`);
}
export function ociErrorText(error: unknown): string {
  return translateError(error && typeof error === "object" ? error as ErrorLike : { code: "API_UNAVAILABLE" });
}
