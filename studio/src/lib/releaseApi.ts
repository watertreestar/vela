import { API_URL, downloadFile, request } from "./api";
import type { BuildQAQualification, BuildRecord } from "../types/vela";

export type ReleaseChannel = "beta" | "rc" | "stable";
export interface ProductNotes {
  releaseTitle: string;
  releaseNotesMarkdown: string;
  upgradeNotice?: string;
  audience?: string;
  changeItems?: { type: string; text: string }[];
  confirmed: boolean;
  updatedBy?: string;
  updatedAt?: string;
}
export interface EngineeringNotes {
  migrationGuide?: string;
  noMigrationRequired: boolean;
  breakingChanges?: string[];
  noBreakingChanges: boolean;
  rollbackGuide?: string;
  minDependencies?: string;
  baselineComponentCommits?: Record<string, string>;
  confirmed: boolean;
  updatedBy?: string;
  updatedAt?: string;
}
export interface BoundReleaseBuild {
  target: string;
  sourceQaBuildId: string;
  sourceQaSha256: string;
  buildLockHash: string;
  driftStatus: string;
  driftDiffs?: { componentId: string; fromRef?: string; toRef?: string; changeType: string }[];
  driftAcknowledgedBy?: string;
  repackageStatus: string;
  repackagedBuildId?: string;
  finalSha256?: string;
  displayFileName?: string;
  smokeVerifiedAt?: string;
  windowsSigningRequested?: boolean;
  windowsSigningApplied?: boolean;
  windowsSigningStatus?: string;
  repackageError?: string;
}
export interface ProductRelease {
  id: string;
  productId: string;
  version: string;
  targetChannel: ReleaseChannel;
  targetPlatforms: string[];
  windowsSigning?: boolean;
  createdBy: string;
  docsStatus: string;
  artifactsStatus: string;
  repackageStatus: string;
  releaseStatus: string;
  productNotes?: ProductNotes;
  productNotesRevision: number;
  engineeringNotes?: EngineeringNotes;
  engineeringNotesRevision: number;
  boundBuilds?: BoundReleaseBuild[];
  revision: number;
  notesRevisions?: { revision: number; reason: string; editedBy: string; editedAt: string }[];
  finalApproval?: { decidedBy: string; decidedAt: string; comment?: string };
  updatedAt?: string;
  publishedAt?: string;
  notesRepackagePending?: boolean;
}
export interface ChannelPolicy {
  channel: string;
  target?: string;
  accessMode: "platform" | "token" | "public";
  tokenSecretRef?: string;
}
export interface ChannelPointer {
  productId: string;
  target: string;
  channel: string;
  currentProductReleaseId: string;
  currentBuildId: string;
  currentVersion: string;
  sha256: string;
  displayFileName?: string;
  history?: { buildId: string; version: string; action: string; reason?: string; actorId: string; activatedAt: string }[];
}
const releasePath = (id: string): string => `/api/product-releases/${encodeURIComponent(id)}`;
export function listProductReleases(productId = ""): Promise<ProductRelease[]> {
  return request(`/api/product-releases${productId ? `?productId=${encodeURIComponent(productId)}` : ""}`);
}
export function getProductRelease(id: string): Promise<ProductRelease> { return request(releasePath(id)); }
export function createProductRelease(input: { productId: string; version: string; targetChannel: ReleaseChannel; targetPlatforms: string[]; windowsSigning?: boolean; cloneFromReleaseId?: string }): Promise<ProductRelease> {
  return request("/api/product-releases", { method: "POST", body: JSON.stringify(input) });
}
export function saveProductNotes(release: ProductRelease, notes: ProductNotes): Promise<ProductRelease> {
  return request(`${releasePath(release.id)}/product-notes`, { method: "PUT", body: JSON.stringify({ expectedProductNotesRevision: release.productNotesRevision, ...notes }) });
}
export function saveEngineeringNotes(release: ProductRelease, notes: EngineeringNotes): Promise<ProductRelease> {
  return request(`${releasePath(release.id)}/engineering-notes`, { method: "PUT", body: JSON.stringify({ expectedEngineeringNotesRevision: release.engineeringNotesRevision, ...notes }) });
}
export function releaseAction(release: ProductRelease, action: "bind-build" | "acknowledge-drift" | "repackage" | "publish" | "cancel" | "repackage-notes", input: Record<string, unknown> = {}): Promise<ProductRelease> {
  return request(`${releasePath(release.id)}/${action}`, { method: "POST", body: JSON.stringify({ expectedRevision: release.revision, ...input }) });
}
export function unbindReleaseBuild(release: ProductRelease, target: string): Promise<ProductRelease> {
  return request(`${releasePath(release.id)}/bind-build/${encodeURIComponent(target)}`, { method: "DELETE", body: JSON.stringify({ expectedRevision: release.revision }) });
}
export function patchPublishedNotes(release: ProductRelease, input: { reason: string; productNotes?: ProductNotes; engineeringNotes?: EngineeringNotes }): Promise<ProductRelease> {
  return request(`${releasePath(release.id)}/notes`, { method: "PATCH", body: JSON.stringify({ expectedRevision: release.revision, ...input }) });
}
export function qualifyBuild(id: string, input: BuildQAQualification): Promise<BuildRecord> {
  return request(`/api/builds/${encodeURIComponent(id)}/qa-qualification`, { method: "PUT", body: JSON.stringify(input) });
}
export function saveChannelPolicies(id: string, policies: ChannelPolicy[]): Promise<ChannelPolicy[]> {
  return request(`/api/products/${encodeURIComponent(id)}/channel-policies`, { method: "PUT", body: JSON.stringify({ policies }) });
}
export function rollbackChannel(pointer: ChannelPointer, targetBuildId: string, reason: string): Promise<ChannelPointer> {
  return request(`/api/products/${encodeURIComponent(pointer.productId)}/channels/${encodeURIComponent(pointer.target)}/${encodeURIComponent(pointer.channel)}/rollback`, { method: "POST", body: JSON.stringify({ targetBuildId, reason }) });
}
export function getProductChannels(id: string): Promise<{ pointers: ChannelPointer[]; policies: ChannelPolicy[] }> { return request(`/api/products/${encodeURIComponent(id)}/channels`); }
export function channelLatestUrl(pointer: Pick<ChannelPointer, "productId" | "target" | "channel">): string {
  return `${API_URL}/api/releases/${encodeURIComponent(pointer.productId)}/${encodeURIComponent(pointer.target)}/${encodeURIComponent(pointer.channel)}/latest`;
}
export function channelDownloadUrl(pointer: Pick<ChannelPointer, "productId" | "target" | "channel">): string {
  return `${API_URL}/api/releases/${encodeURIComponent(pointer.productId)}/${encodeURIComponent(pointer.target)}/${encodeURIComponent(pointer.channel)}/download`;
}
export function downloadChannelRelease(pointer: ChannelPointer): Promise<void> {
  const fallback = `${pointer.productId}-${pointer.target}-${pointer.currentVersion || pointer.channel}`;
  return downloadFile(channelDownloadUrl(pointer), pointer.displayFileName || fallback);
}
