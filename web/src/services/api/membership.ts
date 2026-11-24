import { http } from "@/services/api/request";

export type MembershipTier = "free" | "creator" | "pro";
export type MembershipGrant = { id: string; userId: string; paymentOrderId: string; productName: string; tier: MembershipTier; startsAt: string; expiresAt: string };
export type MembershipStatus = { tier: MembershipTier; expiresAt?: string; serverTime: string; grants: MembershipGrant[] };
export type MembershipContent = { id: string; title: string; summary: string; tier: Exclude<MembershipTier, "free">; enabled: boolean; createdAt: string; updatedAt: string };
export type MembershipContentInput = Pick<MembershipContent, "title" | "summary" | "tier" | "enabled"> & { content: string };
export const membershipTierName = (tier: MembershipTier) => ({ free: "免费账户", creator: "创作会员", pro: "专业会员" })[tier];
export const getMembership = () => http.get<MembershipStatus>("/membership");
export const listMembershipContents = (admin = false) => http.get<{ contents: MembershipContent[] }>(admin ? "/admin/membership/contents" : "/membership/contents");
export const getMembershipContent = (id: string) => http.get<MembershipContent & { content: string }>(`/membership/contents/${encodeURIComponent(id)}`);
export const saveMembershipContent = (input: MembershipContentInput, id?: string) => (id ? http.put<MembershipContent>(`/admin/membership/contents/${encodeURIComponent(id)}`, input) : http.post<MembershipContent>("/admin/membership/contents", input));
