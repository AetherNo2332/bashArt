import { http } from "./request";

export type InvitationTier = "standard" | "special_invited";

export type Invitation = {
    id: string;
    label: string;
    maxUses: number;
    usedCount: number;
    pricingTier: InvitationTier;
    expiresAt: string;
    revokedAt?: string;
    createdBy: string;
    createdAt: string;
};

export type InvitationUse = {
    id: string;
    invitationId: string;
    userId: string;
    pricingTier: InvitationTier;
    createdAt: string;
};

export type CreatedInvitation = { invitation: Invitation; code: string };
export type CreateInvitationInput = { label: string; maxUses: number; expiresInDays: number; pricingTier: InvitationTier };

export const invitationPageSize = 20;

export const listInvitations = (page: number) => http.get<{ items: Invitation[]; total: number }>("/admin/invitations", { params: { page, pageSize: invitationPageSize } });

export async function createInvitation(input: CreateInvitationInput) {
    const result = await http.post<CreatedInvitation>("/admin/invitations", input);
    if (!result?.invitation?.id || !/^ST-[0-9A-F]{48}$/.test(result.code)) {
        throw new Error("未收到完整邀请码，请先刷新列表，核对是否已创建");
    }
    return result;
}

export const revokeInvitation = (id: string) => http.post<{ revoked: boolean }>(`/admin/invitations/${encodeURIComponent(id)}/revoke`, {});
export const listInvitationUses = (id: string) => http.get<InvitationUse[]>(`/admin/invitations/${encodeURIComponent(id)}/uses`);
