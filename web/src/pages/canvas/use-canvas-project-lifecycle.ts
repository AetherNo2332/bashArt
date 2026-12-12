import { translate } from "@/i18n";
import { markAgentCanvasEntrance } from "@/lib/canvas/agent-canvas-entrance";
import { agentCanvasFocusTargets, type AgentCanvasFocus } from "@/lib/canvas/agent-canvas-focus";
import { useCallback, useEffect, useMemo, useRef, useState, type Dispatch, type MutableRefObject, type SetStateAction } from "react";
import { App } from "antd";
import { useNavigate } from "react-router";

import { canvasAppearanceBaseTheme, canvasAppearanceForTheme, darkCanvasAppearance, DEFAULT_CANVAS_BACKGROUND_MODE, normalizeCanvasAppearance, type CanvasAppearance } from "@/lib/canvas/canvas-appearance";
import type { CanvasBackgroundMode } from "@/lib/canvas-theme";
import { removeCanvasDrawing } from "@/lib/canvas/canvas-drawing-storage";
import { normalizeCanvasNodeTimestamps } from "@/lib/canvas/canvas-node-timestamps";
import { canvasPersistentNodes } from "@/lib/canvas/canvas-persistent-nodes";
import { projectReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import { withCanvasEdgePresentation } from "@/lib/canvas/canvas-edge-presentation";
import { hydrateAssistantImages, resetInterruptedGeneration } from "@/lib/canvas/canvas-project-generation";
import { listAddedSkills, type Skill } from "@/services/api/skills";
import {
    createCanvasProjectWithRemoteSync,
    deleteCanvasProjectsWithRemoteSync,
    loadCanvasProjectForEditing,
    saveRemoteUserDataNow,
    prepareCanvasForCloudAction,
    subscribeAgentCanvasRefresh,
    refreshCanvasAfterAgent,
    runCanvasEventCatchUp,
    notifyCanvasEventChange,
    disposeCanvasEventCatchUps,
} from "@/services/user-data-sync";
import { getCanvasSyncStatus } from "@/services/api/user-data";
import { canvasEditLeases } from "@/services/canvas-edit-leases";
import { startCanvasAuthorityProbePolling } from "@/services/canvas-event-authority-probe";
import { subscribeCanvasRealtime } from "@/services/canvas-realtime";
import { getActiveUserScope } from "@/lib/user-scope";
import { waitForCanvasSync } from "@/lib/canvas/sync-recovery";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasThemeStore } from "@/stores/canvas/use-canvas-theme-store";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import { useUserStore } from "@/stores/use-user-store";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, ViewportTransform } from "@/types/canvas";
import type { CanvasHistorySnapshot } from "./use-canvas-history";
import { installCanvasProjectionEvent } from "./install-canvas-projection-event";

type UseCanvasProjectLifecycleOptions = {
    projectId: string;
    projectLoaded: boolean;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    chatSessions: CanvasAssistantSession[];
    activeChatId: string | null;
    canvasAppearance: CanvasAppearance;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    viewport: ViewportTransform;
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    connectionsRef: MutableRefObject<CanvasConnection[]>;
    chatSessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeChatIdRef: MutableRefObject<string | null>;
    viewportRef: MutableRefObject<ViewportTransform>;
    historyPausedRef: MutableRefObject<boolean>;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setChatSessions: Dispatch<SetStateAction<CanvasAssistantSession[]>>;
    setActiveChatId: Dispatch<SetStateAction<string | null>>;
    setCanvasAppearance: Dispatch<SetStateAction<CanvasAppearance>>;
    setBackgroundMode: Dispatch<SetStateAction<CanvasBackgroundMode>>;
    setShowImageInfo: Dispatch<SetStateAction<boolean>>;
    setViewport: Dispatch<SetStateAction<ViewportTransform>>;
    setProjectLoaded: Dispatch<SetStateAction<boolean>>;
    resetHistory: (snapshot: CanvasHistorySnapshot) => void;
    cleanupAssetImages: (options?: unknown) => void;
    cleanupCanvasFiles: (extra?: unknown) => void;
};

export function useCanvasProjectLifecycle({
    projectId,
    projectLoaded,
    nodes,
    connections,
    chatSessions,
    activeChatId,
    canvasAppearance,
    backgroundMode,
    showImageInfo,
    viewport,
    nodesRef,
    connectionsRef,
    chatSessionsRef,
    activeChatIdRef,
    viewportRef,
    historyPausedRef,
    setNodes,
    setConnections,
    setChatSessions,
    setActiveChatId,
    setCanvasAppearance,
    setBackgroundMode,
    setShowImageInfo,
    setViewport,
    setProjectLoaded,
    resetHistory,
    cleanupAssetImages,
    cleanupCanvasFiles,
}: UseCanvasProjectLifecycleOptions) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const hydrated = useCanvasStore((state) => state.hydrated);
    const sessionHydrated = useUserStore((state) => state.hydrated);
    const userId = useUserStore((state) => state.user?.id);
    const openProject = useCanvasStore((state) => state.openProject);
    const updateProject = useCanvasStore((state) => state.updateProject);
    const renameProject = useCanvasStore((state) => state.renameProject);
    const currentProject = useCanvasStore((state) => state.projects.find((project) => project.id === projectId));
    const [addedSkills, setAddedSkills] = useState<Skill[]>([]);
    const [loadError, setLoadError] = useState("");
    const [loadAttempt, setLoadAttempt] = useState(0);
    const [agentFocus, setAgentFocus] = useState<{ projectId: string; focus: AgentCanvasFocus } | null>(null);
    const viewportSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const observedContentRef = useRef<CanvasHistorySnapshot | null>(null);
    const persistentNodesRef = useRef<CanvasNodeData[]>([]);
    const persistentNodes = useMemo(() => {
        persistentNodesRef.current = canvasPersistentNodes(nodes, persistentNodesRef.current);
        return persistentNodesRef.current;
    }, [nodes]);
    const editorReadyRef = useRef(false);

    useEffect(() => {
        if (!hydrated || !sessionHydrated) return;
        let cancelled = false;
        // Keep load intent on the refs until this attempt finishes. React Strict
        // Mode remounts the effect; consuming the flags here would turn "load
        // latest" into a normal open and immediately recreate the conflict.
        const keepEditor = editorReadyRef.current;
        if (!keepEditor) {
            editorReadyRef.current = false;
            setProjectLoaded(false);
            setLoadError("");
            observedContentRef.current = null;
        }
        const applyRestoredProject = (targetProject: CanvasProject) => {
            if (cancelled) return;
            const fallbackTheme = useCanvasThemeStore.getState().theme;
            const restoredAppearance = darkCanvasAppearance(targetProject.appearance ? normalizeCanvasAppearance(targetProject.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme));
            const initialNodes = normalizeCanvasNodeTimestamps(resetInterruptedGeneration(targetProject.nodes), {
                createdAt: targetProject.createdAt,
                updatedAt: targetProject.updatedAt,
            });
            const projectedConnections = projectReferenceConnections(initialNodes, targetProject.connections, targetProject.referenceFieldsVersion).map((connection) => withCanvasEdgePresentation(connection, targetProject.edgePresentation));
            const snapshot: CanvasHistorySnapshot = {
                nodes: initialNodes,
                // Agent 写入的引用字段在打开时投影为可见连线；浏览器 operations 保存不会替编辑器补线。
                connections: projectedConnections,
                chatSessions: targetProject.chatSessions || [],
                activeChatId: targetProject.activeChatId || null,
                canvasAppearance: restoredAppearance,
                backgroundMode: targetProject.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
                showImageInfo: targetProject.showImageInfo || false,
                referenceFieldsVersion: targetProject.referenceFieldsVersion,
            };
            observedContentRef.current = snapshot;
            chatSessionsRef.current = snapshot.chatSessions;
            activeChatIdRef.current = snapshot.activeChatId;
            nodesRef.current = snapshot.nodes;
            connectionsRef.current = snapshot.connections;
            viewportRef.current = targetProject.viewport;
            setNodes(snapshot.nodes);
            setConnections(snapshot.connections);
            setChatSessions(snapshot.chatSessions);
            setActiveChatId(snapshot.activeChatId);
            setCanvasAppearance(snapshot.canvasAppearance);
            useCanvasThemeStore.getState().setTheme(canvasAppearanceBaseTheme(snapshot.canvasAppearance, fallbackTheme));
            setBackgroundMode(snapshot.backgroundMode);
            setShowImageInfo(snapshot.showImageInfo);
            setViewport(targetProject.viewport);
            resetHistory(snapshot);
            editorReadyRef.current = true;
            setProjectLoaded(true);
        };

        const load = async () => {
            const cachedProject = useCanvasStore.getState().projects.find((p) => p.id === projectId);
            if (cachedProject) {
                // 本地已有该画布的持久化缓存：先以本地数据秒开渲染，彻底消除白屏与等待
                applyRestoredProject(cachedProject);
            }
            const loadedProject = await waitForCanvasSync(loadCanvasProjectForEditing(projectId, { onLoad: applyRestoredProject }));
            if (cancelled) return;
            if (!loadedProject) {
                if (!cachedProject) navigate("/canvas", { replace: true });
                return;
            }
            const project = useCanvasStore.getState().projects.find((p) => p.id === projectId) || loadedProject;

            // 画布媒体由节点自己的视口观察器按需加载；打开时遍历并解析全部节点会让大画布形成 N+1 资源读取。
            void hydrateAssistantImages(project.chatSessions || [])
                .then((hydratedSessions) => {
                    if (!cancelled)
                        setChatSessions((current) => {
                            const merged = mergeHydratedSessions(current, hydratedSessions);
                            if (observedContentRef.current?.chatSessions === current) observedContentRef.current = { ...observedContentRef.current, chatSessions: merged };
                            return merged;
                        });
                })
                .catch(() => {
                    if (!cancelled) message.warning(translate("canvasPage.lifecycle.assistantAssetsRestoreFailed"));
                });
        };
        void load()
            .then(() => {
                if (cancelled) return;
            })
            .catch((error) => {
                if (cancelled) return;
                useSyncProgressStore.getState().setProjectProgress(projectId, {
                    phase: "pending",
                    errorKind: "network",
                    message: error instanceof Error ? translate("canvasPage.lifecycle.syncFailedWithReason", { error: error.message }) : translate("canvasPage.lifecycle.syncFailed"),
                });
                // A cached editor may have become ready during this very load.
                // Do not cover it with the cold-start error screen.
                if (editorReadyRef.current) setLoadError("");
                else setLoadError(error instanceof Error ? error.message : translate("canvasPage.lifecycle.loadFailed"));
            });
        return () => {
            cancelled = true;
        };
    }, [hydrated, sessionHydrated, loadAttempt, message, navigate, openProject, projectId, resetHistory, setActiveChatId, setBackgroundMode, setCanvasAppearance, setChatSessions, setConnections, setNodes, setShowImageInfo, setViewport]);

    useEffect(() => {
        if (!projectLoaded) return;
        let cancelled = false;
        listAddedSkills()
            .then(({ skills }) => {
                if (!cancelled) setAddedSkills(skills);
            })
            .catch(() => {
                if (!cancelled) setAddedSkills([]);
            });
        return () => {
            cancelled = true;
        };
    }, [projectLoaded]);

    useEffect(
        () =>
            subscribeAgentCanvasRefresh((project, previous, source, changes) => {
                if (!projectLoaded || project.id !== projectId) return;
                if (source === "sync" || source === "restore") {
                    const fallbackTheme = useCanvasThemeStore.getState().theme;
                    // 与 source="event" 同一套 refs 构造 editor，不再走 rebaseCanvasLocalEdits。
                    // restore 的产品语义是"放弃本地未确认编辑、恢复到历史快照"：restore 的 editor 取 previous（=历史恢复
                    // 已落到 store 的快照）字段语义，使 install 的页级谓词（editor 字段 === previous 同字段）判定无本地 delta，
                    // 从而完整采用 project 快照；若照搬当前 refs（可能滞后于历史快照的旧本地编辑），这些值会被谓词当成
                    // "待同步草稿"保留，restore 失效。sync 则用当前 refs 保留本地编辑。
                    const restoreEditor = source === "restore";
                    const { snapshot, projection, viewport: installedViewport } = installCanvasProjectionEvent({
                        previous,
                        project,
                        fallbackTheme,
                        editor: {
                            nodes: restoreEditor ? previous?.nodes ?? [] : nodesRef.current,
                            connections: restoreEditor ? previous?.connections ?? [] : connectionsRef.current,
                            chatSessions: restoreEditor ? previous?.chatSessions ?? [] : chatSessionsRef.current,
                            activeChatId: restoreEditor ? previous?.activeChatId ?? null : activeChatIdRef.current,
                            canvasAppearance: restoreEditor
                                ? previous?.appearance ? normalizeCanvasAppearance(previous.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme)
                                : canvasAppearance,
                            backgroundMode: restoreEditor ? previous?.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE : backgroundMode,
                            showImageInfo: restoreEditor ? previous?.showImageInfo || false : showImageInfo,
                            referenceFieldsVersion: restoreEditor ? previous?.referenceFieldsVersion : observedContentRef.current?.referenceFieldsVersion,
                            viewport: restoreEditor ? previous?.viewport : viewportRef.current,
                        },
                    });
                    observedContentRef.current = projection;
                    nodesRef.current = snapshot.nodes;
                    connectionsRef.current = snapshot.connections;
                    chatSessionsRef.current = snapshot.chatSessions;
                    activeChatIdRef.current = snapshot.activeChatId;
                    setNodes(snapshot.nodes);
                    setConnections(snapshot.connections);
                    setChatSessions(snapshot.chatSessions);
                    setActiveChatId(snapshot.activeChatId);
                    setCanvasAppearance(snapshot.canvasAppearance);
                    setBackgroundMode(snapshot.backgroundMode);
                    setShowImageInfo(snapshot.showImageInfo);
                    setViewport(installedViewport);
                    if (source === "restore") resetHistory(snapshot);
                    setLoadError("");
                    return;
                }
                if (source === "event") {
                    // 消费者驱动的完整规范投影安装：不做整份三方 merge；按字段保留页面未落盘编辑（见 installCanvasProjectionEvent）。
                    // 第 4 参 changes=本次事件页级 delta，交给 install 走字段级安装；sync/restore 分支不传，保留其安装语义。
                    const fallbackTheme = useCanvasThemeStore.getState().theme;
                    const { snapshot, projection, viewport: installedViewport } = installCanvasProjectionEvent({
                        previous,
                        project,
                        fallbackTheme,
                        changes,
                        editor: {
                            nodes: nodesRef.current,
                            connections: connectionsRef.current,
                            chatSessions: chatSessionsRef.current,
                            activeChatId: activeChatIdRef.current,
                            canvasAppearance,
                            backgroundMode,
                            showImageInfo,
                            referenceFieldsVersion: observedContentRef.current?.referenceFieldsVersion,
                            viewport: viewportRef.current,
                        },
                    });
                    // observedContentRef 记录完整事件投影（含所有非节点字段）；本地保留字段相对它仍是 delta，
                    // 由下方既有编辑回写持久到 store，避免旧 chatSessions/appearance 等覆盖刚安装的远端值。
                    observedContentRef.current = projection;
                    nodesRef.current = snapshot.nodes;
                    connectionsRef.current = snapshot.connections;
                    chatSessionsRef.current = snapshot.chatSessions;
                    activeChatIdRef.current = snapshot.activeChatId;
                    setNodes(snapshot.nodes);
                    setConnections(snapshot.connections);
                    setChatSessions(snapshot.chatSessions);
                    setActiveChatId(snapshot.activeChatId);
                    setCanvasAppearance(snapshot.canvasAppearance);
                    setBackgroundMode(snapshot.backgroundMode);
                    setShowImageInfo(snapshot.showImageInfo);
                    setViewport(installedViewport);
                    setLoadError("");
                    return;
                }
                // Apply server projection changesets without three-way canvas merge.
                if (observedContentRef.current) {
                    observedContentRef.current = { ...observedContentRef.current, nodes: project.nodes, connections: project.connections };
                }

                nodesRef.current = project.nodes;
                connectionsRef.current = project.connections;
                setNodes(project.nodes);
                setConnections(project.connections);
                const focus = agentCanvasFocusTargets(previous, project);
                if (focus) {
                    const liveById = new Map(project.nodes.map((node) => [node.id, node]));
                    const nodes = focus.nodes.map((node) => liveById.get(node.id)).filter((node): node is CanvasNodeData => Boolean(node));
                    if (nodes.length) setAgentFocus({ projectId: project.id, focus: { ...focus, nodes } });
                }
            }),
        [
            projectId,
            projectLoaded,
            nodesRef,
            connectionsRef,
            chatSessionsRef,
            activeChatIdRef,
            canvasAppearance,
            backgroundMode,
            showImageInfo,
            setNodes,
            setConnections,
            setChatSessions,
            setActiveChatId,
            setCanvasAppearance,
            setBackgroundMode,
            setShowImageInfo,
            setViewport,
            resetHistory,
        ],
    );

    useEffect(() => {
        if (!projectLoaded || !sessionHydrated) return;
        const scope = getActiveUserScope();
        let connected = false;
        let agentActive = false;
        // Lease maintenance must continue independently of remote notifications.
        let ticking = false;
        const tick = async () => {
            if (ticking || scope !== getActiveUserScope() || navigator.onLine === false) return;
            ticking = true;
            try {
                await canvasEditLeases.tick(projectId);
            } finally {
                ticking = false;
            }
        };
        const leaseTimer = setInterval(() => {
            void tick();
        }, 2000);
        void tick();
        // BC5：内容核对门控/追赶单飞/轮询适配收敛到共享调度入口；生命周期只提供状态轮询体与实时订阅。
        const authorityProbe = startCanvasAuthorityProbePolling({
            canvasId: projectId,
            pollStatus: async (signal) => {
                if (scope !== getActiveUserScope()) return;
                const token = canvasEditLeases.statusToken(projectId);
                const status = await getCanvasSyncStatus(projectId, signal);
                if (signal.aborted || scope !== getActiveUserScope()) return;
                agentActive = Boolean(status.agent);
                canvasEditLeases.status(projectId, status, token);
                // 内容刷新职责已收敛到事件消费管道（旧 refreshCanvasAfterAgent 出口原样保留，退役归切片 D 之后）；
                // 此处只保留 agentActive/租约状态，status 端点零内容 GET。
            },
            runCatchUp: runCanvasEventCatchUp,
            // 状态轮询节奏维持现状（agentActive/connected 分支原样）：不并入内容降频（D2-10'）。
            interval: () => (connected && !agentActive ? 30000 : 2000),
            listen: (wake, requestProbe) =>
                subscribeCanvasRealtime(projectId, (state, event) => {
                    const disconnected = connected && !state.connected;
                    connected = state.connected;
                    if (event === "canvas_changed") {
                        // §3.1 去 actor 特判：frontend/agent/program 任意面一律同一零副作用通知入口（只推进目标水位+排程）。
                        const change = state.change;
                        notifyCanvasEventChange(projectId, change ? { revision: change.revision, documentEpoch: change.documentEpoch, eventSeq: change.eventSeq } : {});
                        return;
                    }
                    if (event === "invalidate" || disconnected) {
                        // §3.1/§8 触发点②③④：welcome/invalidate/断线重连=一次保守核对（下一次轮询强制内容核对）。
                        requestProbe();
                        wake();
                    }
                }),
            onProbeError: (error) => console.warn("画布事件追赶失败，保留确认检查点等待下次触发", error),
        });
        return () => {
            authorityProbe.stop();
            clearInterval(leaseTimer);
            // 订阅 scope 即关：中止在途追赶并注销该画布上下文；持久确认检查点按账号 scope 保留。
            disposeCanvasEventCatchUps(projectId);
        };
    }, [projectId, projectLoaded, sessionHydrated, userId]);

    useEffect(() => {
        if (!projectLoaded || historyPausedRef.current) return;
        const snapshot = { nodes: persistentNodes, connections, chatSessions, activeChatId, canvasAppearance, backgroundMode, showImageInfo };
        if (!observedContentRef.current || sameCanvasHistorySnapshot(observedContentRef.current, snapshot)) return;
        observedContentRef.current = snapshot;
        const patch = { nodes: persistentNodes, connections, chatSessions, activeChatId, appearance: canvasAppearance, backgroundMode, showImageInfo };
        const stored = useCanvasStore.getState().projects.find((project) => project.id === projectId);
        // 远端结果投影到编辑器不是一次本地编辑，避免改写时间戳并触发反向保存。
        if (stored && sameCanvasPatch(stored, patch)) return;
        updateProject(projectId, patch);
    }, [activeChatId, backgroundMode, canvasAppearance, chatSessions, connections, historyPausedRef, persistentNodes, projectId, projectLoaded, showImageInfo, updateProject]);

    useEffect(() => {
        if (!projectLoaded) return;
        if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        viewportSaveTimerRef.current = setTimeout(() => {
            updateProject(projectId, { viewport: viewportRef.current });
            viewportSaveTimerRef.current = null;
        }, 500);
        return () => {
            if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        };
    }, [projectId, projectLoaded, updateProject, viewport, viewportRef]);

    useEffect(
        () => () => {
            if (!projectLoaded) return;
            if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
            updateProject(projectId, { viewport: viewportRef.current });
        },
        [projectId, projectLoaded, updateProject, viewportRef],
    );

    const createAndOpenProject = useCallback(() => {
        void createCanvasProjectWithRemoteSync(translate("canvasPage.lifecycle.defaultCanvasName", { index: useCanvasStore.getState().projects.length + 1 })).then(({ id, syncError }) => {
            if (syncError) console.warn("新画布等待后台同步", syncError);
            navigate(`/canvas/${id}`);
        });
    }, [message, navigate]);

    const deleteCurrentProject = useCallback(async () => {
        const drawingIds = nodesRef.current.flatMap((node) => (node.type === "drawing" && node.metadata?.drawingId ? [node.metadata.drawingId] : []));
        try {
            await deleteCanvasProjectsWithRemoteSync([projectId]);
        } catch (error) {
            message.error(error instanceof Error ? translate("canvasPage.lifecycle.deleteFailedWithReason", { error: error.message }) : translate("canvasPage.lifecycle.deleteFailed"));
            return;
        }
        if (drawingIds.length) {
            void Promise.all(drawingIds.map((drawingId) => removeCanvasDrawing(projectId, drawingId))).catch(() => message.warning("项目已删除，但部分本地绘图缓存清理失败"));
        }
        cleanupAssetImages();
        navigate("/canvas");
    }, [cleanupAssetImages, message, navigate, nodesRef, projectId]);

    const renameCurrentProject = useCallback(
        (title: string) => {
            renameProject(projectId, title);
            // 标题是画布列表和分享入口的元数据，重命名后立即提交，避免只停留在浏览器缓存。
            void saveRemoteUserDataNow(projectId).catch((error) => {
                // 后台同步状态统一显示在同步面板，避免每次重试都打断编辑。
                void error;
            });
        },
        [message, projectId, renameProject],
    );

    const persistLocalEdits = useCallback(
        async (options: { flush?: boolean } = {}) => {
            const durableNodes = canvasPersistentNodes(nodesRef.current, observedContentRef.current?.nodes);
            const snapshot = { nodes: durableNodes, connections: connectionsRef.current, chatSessions, activeChatId, canvasAppearance, backgroundMode, showImageInfo };
            if (observedContentRef.current && !sameCanvasHistorySnapshot(observedContentRef.current, snapshot)) {
                updateProject(projectId, {
                    nodes: durableNodes,
                    connections: connectionsRef.current,
                    chatSessions,
                    activeChatId,
                    appearance: canvasAppearance,
                    backgroundMode,
                    showImageInfo,
                    viewport: viewportRef.current,
                });
                observedContentRef.current = snapshot;
            }
            updateProject(projectId, { viewport: viewportRef.current });
            if (options.flush !== false) await waitForCanvasSync(flushCanvasStorePersistence());
        },
        [activeChatId, backgroundMode, canvasAppearance, chatSessions, connectionsRef, nodesRef, projectId, showImageInfo, updateProject, viewportRef],
    );

    const saveCanvasProject = useCallback(
        async (options: { requireRemote?: boolean } = {}): Promise<boolean> => {
            try {
                await persistLocalEdits();
            } catch (error) {
                console.warn("画布本地持久化暂未完成", error);
            }
            try {
                if (options.requireRemote === false) {
                    await saveRemoteUserDataNow(projectId);
                    message.success("画布已保存到云端");
                } else {
                    await prepareCanvasForCloudAction(projectId);
                    message.success("画布已保存到云端");
                }
                return true;
            } catch (error) {
                console.warn("画布等待后台同步", error);
                return false;
            }
        },
        [message, persistLocalEdits, projectId],
    );

    const prepareCanvasForServerAction = useCallback(async () => {
        await persistLocalEdits();
        await prepareCanvasForCloudAction(projectId);
    }, [persistLocalEdits, projectId]);

    const refreshCanvasAfterHistoryRestore = useCallback(async () => {
        await refreshCanvasAfterAgent(projectId, "restore");
    }, [projectId]);

    const clearCanvasFiles = useCallback(() => {
        cleanupCanvasFiles({ projectId, nodes: [], chatSessions: [] });
    }, [cleanupCanvasFiles, projectId]);

    return {
        loadError,
        retryLoad: () => setLoadAttempt((attempt) => attempt + 1),
        addedSkills,
        agentFocus: agentFocus?.projectId === projectId ? agentFocus.focus : null,
        clearCanvasFiles,
        createAndOpenProject,
        currentProject,
        deleteCurrentProject,
        renameCurrentProject,
        saveCanvasProject,
        prepareCanvasForServerAction,
        refreshCanvasAfterHistoryRestore,
        persistLocalEdits,
        updateProject,
    };
}

function sameCanvasHistorySnapshot(left: CanvasHistorySnapshot, right: CanvasHistorySnapshot) {
    return (
        left.nodes === right.nodes &&
        left.connections === right.connections &&
        left.chatSessions === right.chatSessions &&
        left.activeChatId === right.activeChatId &&
        left.canvasAppearance === right.canvasAppearance &&
        left.backgroundMode === right.backgroundMode &&
        left.showImageInfo === right.showImageInfo &&
        left.referenceFieldsVersion === right.referenceFieldsVersion
    );
}

function sameCanvasPatch(project: CanvasProject, patch: Pick<CanvasProject, "nodes" | "connections" | "chatSessions" | "activeChatId" | "backgroundMode" | "showImageInfo"> & { appearance: CanvasProject["appearance"] }) {
    return (
        project.nodes === patch.nodes &&
        project.connections === patch.connections &&
        project.chatSessions === patch.chatSessions &&
        project.activeChatId === patch.activeChatId &&
        project.appearance === patch.appearance &&
        project.backgroundMode === patch.backgroundMode &&
        project.showImageInfo === patch.showImageInfo
    );
}

function mergeHydratedSessions(currentSessions: CanvasAssistantSession[], hydratedSessions: CanvasAssistantSession[]) {
    const hydratedById = new Map(hydratedSessions.map((session) => [session.id, session]));
    return currentSessions.map((session) => {
        const hydrated = hydratedById.get(session.id);
        if (!hydrated) return session;
        const hydratedMessages = new Map(hydrated.messages.map((message) => [message.id, message]));
        return {
            ...session,
            messages: session.messages.map((message) => {
                const hydratedMessage = hydratedMessages.get(message.id);
                if (!hydratedMessage || !message.references?.length) return message;
                const hydratedReferences = new Map((hydratedMessage.references || []).map((reference) => [reference.id, reference]));
                return {
                    ...message,
                    references: message.references.map((reference) => {
                        const hydratedReference = hydratedReferences.get(reference.id);
                        return hydratedReference ? { ...reference, dataUrl: hydratedReference.dataUrl, storageKey: hydratedReference.storageKey } : reference;
                    }),
                };
            }),
        };
    });
}
