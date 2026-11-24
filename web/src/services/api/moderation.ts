import { http } from "./request";

export interface ModerationSettings {
    reportEmail: string;
    reportPhone: string;
    responsiblePerson: string;
    patrolIntervalHours: number;
}
export interface ModerationCase {
    id: string;
    reporterId: string;
    category: string;
    source: string;
    description: string;
    location: string;
    contact: string;
    status: string;
    resourceId: string;
    quarantined: boolean;
    resourceSnapshot: string;
    evidenceJson: string;
    publicReply: string;
    version: number;
    createdAt: string;
    updatedAt: string;
}
export interface ModerationEvent {
    id: string;
    actorId: string;
    actorName: string;
    action: string;
    note: string;
    destination: string;
    reference: string;
    createdAt: string;
}
export interface ModerationEvidence {
    resourceId: string;
    kind: string;
    mimeType: string;
    size: number;
    createdAt: string;
}
export interface ModerationDetail {
    case: ModerationCase;
    events: ModerationEvent[];
    blocked: boolean;
}
export interface ModerationPage {
    items: ModerationCase[];
    total: number;
    page: number;
    limit: number;
}
export interface ReportInput {
    category: string;
    description: string;
    location: string;
    contact: string;
    resourceId: string;
    evidenceIds: string[];
}
export interface ModerationAction {
    version: number;
    action: string;
    note: string;
    publicReply?: string;
    resourceId?: string;
    destination?: string;
    reference?: string;
}
export const categoryLabels: Record<string, string> = { illegal: "违法有害信息", sexual: "色情低俗", violence: "暴力恐怖", fraud: "诈骗或虚假信息", privacy: "隐私及人身权益", copyright: "侵权投诉", other: "其他问题或申诉" };
export const statusLabels: Record<string, string> = { pending: "待审核", processing: "处理中", resolved: "已处理", dismissed: "不予采纳" };
export const actionLabels: Record<string, string> = {
    submitted: "收到举报",
    processing: "开始审核",
    resolve: "处理结案",
    dismiss: "不予采纳",
    note: "内部备注",
    bind: "关联资源",
    quarantine: "隔离内容",
    release: "解除隔离",
    reported: "记录人工报送",
    export: "导出记录",
    evidence_view: "查看证据",
    patrol: "人工巡查",
};
export const getReportContact = () => http.get<Pick<ModerationSettings, "reportEmail" | "reportPhone">>("/abuse/contact");
export const submitReport = (input: ReportInput) => http.post<ModerationCase>("/abuse/reports", input);
export const getMyReports = (page = 1) => http.get<ModerationPage>(`/abuse/my?page=${page}&pageSize=20`);
export async function uploadReportEvidence(file: File) {
    const data = new FormData();
    data.append("file", file);
    return http.post<{ id: string; name: string }>("/abuse/evidence", data);
}
export const getModerationCases = (status = "", page = 1) => http.get<ModerationPage>(`/admin/moderation/cases?status=${encodeURIComponent(status)}&page=${page}&pageSize=20`);
export const getModerationDetail = (id: string) => http.get<ModerationDetail>(`/admin/moderation/cases/${encodeURIComponent(id)}`);
export const moderateCase = (id: string, input: ModerationAction) => http.post<ModerationDetail>(`/admin/moderation/cases/${encodeURIComponent(id)}/actions`, input);
export const exportModerationCase = (id: string) => http.post<ModerationDetail>(`/admin/moderation/cases/${encodeURIComponent(id)}/export`, {});
export const getModerationSettings = () => http.get<ModerationSettings>("/admin/moderation/settings");
export const saveModerationSettings = (input: ModerationSettings) => http.put<ModerationSettings>("/admin/moderation/settings", input);
export const getModerationPatrols = () => http.get<ModerationEvent[]>("/admin/moderation/patrols");
export const recordModerationPatrol = (note: string) => http.post("/admin/moderation/patrols", { note });
export function readEvidence(value: string): ModerationEvidence[] {
    try {
        const rows: unknown = JSON.parse(value || "[]");
        return Array.isArray(rows) ? rows.filter((r): r is ModerationEvidence => r && typeof r.resourceId === "string") : [];
    } catch {
        return [];
    }
}
