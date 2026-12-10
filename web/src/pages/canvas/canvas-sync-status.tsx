import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { CloudAlert, CloudCheck, CloudOff, CloudUpload, LoaderCircle } from "lucide-react";
import {
    deriveCanvasSyncPhase,
    getCanvasTargetWatermark,
    hasCanvasEventResetCheck,
    isCanvasEventPersistenceDegraded,
    readCanvasEventConfirmCheckpoint,
    type CanvasConfirmCheckpoint,
    type CanvasSyncDisplayPhase,
    type CanvasTargetWatermark,
} from "@/services/user-data-sync";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import "./canvas-sync-status.css";

type CanvasSyncTone = "done" | "pending" | "error" | "attention";

// §6.2 六态文案（catching_up/resetting 为表占位文案，§14-5 待复审）与展示色调；不得以单一枚举当数据真相（§6.1）。
const PHASE_META: Record<CanvasSyncDisplayPhase, { labelKey: string; tone: CanvasSyncTone; Icon: typeof CloudCheck; spin?: boolean }> = {
    synced: { labelKey: "canvasPage.syncStatus.synced", tone: "done", Icon: CloudCheck },
    pending_local: { labelKey: "canvasPage.syncStatus.pendingLocal", tone: "pending", Icon: CloudUpload },
    submitting: { labelKey: "canvasPage.syncStatus.submitting", tone: "pending", Icon: LoaderCircle, spin: true },
    catching_up: { labelKey: "canvasPage.syncStatus.catchingUp", tone: "pending", Icon: LoaderCircle, spin: true },
    resetting: { labelKey: "canvasPage.syncStatus.resetting", tone: "pending", Icon: LoaderCircle, spin: true },
    conflict: { labelKey: "canvasPage.syncStatus.conflict", tone: "error", Icon: CloudOff },
};

function flagPhaseFromProgress(progress: { phase?: string; errorKind?: string; pendingChanges?: number; localPhase?: string } | undefined) {
    return {
        // 既有 sync-progress 投影：errorKind=conflict 对应 §6.2「后端明确拒绝/缺基线/云端已删」。
        conflict: progress?.errorKind === "conflict",
        inFlight: progress?.phase === "saving" || progress?.phase === "uploading",
        pendingLocal: Boolean(progress && (progress.phase === "local" || progress.phase === "pending" || progress.phase === "error" || (progress.pendingChanges ?? 0) > 0 || progress.localPhase === "pending" || progress.localPhase === "error")),
    };
}

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const { t } = useTranslation();
    const progress = useSyncProgressStore((state) => state.syncingProjects[projectId]);
    const projectRevision = useCanvasStore((state) => state.projects.find((project) => project.id === projectId)?.revision);
    const [checkpointSnapshot, setCheckpointSnapshot] = useState<{ projectId: string; checkpoint: CanvasConfirmCheckpoint | null } | undefined>(undefined);
    const [resetCheck, setResetCheck] = useState(false);
    const [persistenceDegraded, setPersistenceDegraded] = useState(false);
    const [targetWatermark, setTargetWatermark] = useState<CanvasTargetWatermark>(null);
    const checkpoint = checkpointSnapshot?.projectId === projectId ? checkpointSnapshot.checkpoint : undefined;
    const progressKey = `${progress?.phase ?? ""}|${progress?.errorKind ?? ""}|${progress?.pendingChanges ?? ""}|${progress?.localPhase ?? ""}`;

    useEffect(() => {
        let cancelled = false;
        let reading = false;
        const refreshCheapFlags = () => {
            if (cancelled) return;
            // §6.1 catchUp 派生原料（目标水位/reset 核对标记）与 B4 降级可观测；均为同步读取，不产生网络请求。
            setTargetWatermark(getCanvasTargetWatermark(projectId));
            setResetCheck(hasCanvasEventResetCheck(projectId));
            setPersistenceDegraded(isCanvasEventPersistenceDegraded(projectId));
        };
        const refreshCheckpoint = () => {
            if (cancelled || reading) return;
            reading = true;
            void readCanvasEventConfirmCheckpoint(projectId)
                .then((next) => {
                    if (!cancelled) {
                        setCheckpointSnapshot({ projectId, checkpoint: next });
                        refreshCheapFlags();
                    }
                })
                .catch(() => {
                    // 读取失败=无法证明已确认；展示保持保守（按未确认/注意态处理），不假报已同步。
                    if (!cancelled) {
                        setCheckpointSnapshot({ projectId, checkpoint: null });
                        refreshCheapFlags();
                    }
                })
                .finally(() => {
                    reading = false;
                });
        };
        refreshCheapFlags();
        refreshCheckpoint();
        const flagTimer = setInterval(refreshCheapFlags, 2000);
        // 初始追赶/零内容核对完成不必然改 project revision：启动后补读一次；其后由 revision/progress 变化与 30s 慢核对刷新。
        const earlyRetry = setTimeout(refreshCheckpoint, 1500);
        const slowTimer = setInterval(() => {
            refreshCheapFlags();
            if (!document.hidden) refreshCheckpoint();
        }, 30000);
        return () => {
            cancelled = true;
            clearInterval(flagTimer);
            clearInterval(slowTimer);
            clearTimeout(earlyRetry);
        };
    }, [projectId, projectRevision, progressKey]);

    const { conflict, inFlight, pendingLocal } = flagPhaseFromProgress(progress);
    // §6.1 catchingUp=目标水位>确认水位：B 目标水位可用时以其为准（含 epoch 不等归属），否则维持「无检查点/落后于已知远端 revision」近似。
    const targetAhead = Boolean(checkpoint && targetWatermark && (targetWatermark.documentEpoch !== checkpoint.documentEpoch || targetWatermark.eventSeq > checkpoint.eventSeq || targetWatermark.revision > checkpoint.revision));
    const catchingUp = checkpoint === undefined || checkpoint === null || (targetWatermark ? targetAhead : typeof projectRevision === "number" && Number.isFinite(checkpoint.revision) && checkpoint.revision < projectRevision);
    const phase = deriveCanvasSyncPhase({ conflict, resetting: resetCheck, inFlight, catchingUp, pendingLocal });
    const meta = PHASE_META[phase];
    // B4：降级=确认仅会话内存（未持久）。synced/catching_up 不得呈现为「已持久」；改示可区分的注意态。
    const persistenceCaveat = persistenceDegraded && (phase === "synced" || phase === "catching_up");
    const label = t(persistenceCaveat ? "canvasPage.syncStatus.sessionOnly" : meta.labelKey);
    const tone = persistenceCaveat ? "attention" : meta.tone;
    const Icon = persistenceCaveat ? CloudAlert : meta.Icon;
    return (
        <span className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 items-center justify-center rounded-full`} role="status" aria-label={label} title={label}>
            <Icon className={meta.spin && !persistenceCaveat ? "size-4 animate-spin motion-reduce:animate-none" : "size-4"} />
        </span>
    );
}
