import { useState } from "react";
import { App, Button, Pagination } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { studioPortraits } from "@/lib/studio-portraits";
import { addArkPortraitAssetToLibrary, arkPortraitAssetFileUrl, arkPortraitOverviewQueryKey, getArkPortraitOverview } from "@/services/api/ark-portraits";
import { useUserStore } from "@/stores/use-user-store";

const PAGE_SIZE = 12;

export function StudioPortraitsModal({ owner, close, onAdded }: {
    owner: string;
    close: () => void;
    onAdded: (id: string) => Promise<void>;
}) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [page, setPage] = useState(1);
    const [failedImages, setFailedImages] = useState<Set<string>>(() => new Set());
    const query = useQuery({
        queryKey: [...arkPortraitOverviewQueryKey, owner],
        queryFn: ({ signal }) => getArkPortraitOverview(signal),
        refetchOnMount: "always",
    });
    const add = useMutation({
        mutationFn: addArkPortraitAssetToLibrary,
        onSuccess: async ({ assetId }) => {
            if (useUserStore.getState().user?.id !== owner) return;
            message.success("已加入素材库");
            await Promise.all([client.invalidateQueries({ queryKey: arkPortraitOverviewQueryKey }), onAdded(assetId)]);
        },
        onError: (error) => {
            if (useUserStore.getState().user?.id !== owner) return;
            message.error(error.message || "加入素材库失败");
            void client.invalidateQueries({ queryKey: arkPortraitOverviewQueryKey });
        },
    });
    const portraits = studioPortraits(query.data);
    const current = Math.min(page, Math.max(1, Math.ceil(portraits.length / PAGE_SIZE)));
    return (
        <AppModal open title="火山人物" width={800} footer={null} onCancel={close}>
            {query.isFetching && !query.isFetchedAfterMount ? <p role="status">正在读取已授权人物…</p> : query.isError ? (
                <div role="alert">读取火山人物失败。 <Button onClick={() => void query.refetch()}>重试</Button></div>
            ) : portraits.length === 0 ? <p role="status">当前没有已授权的虚拟人物。</p> : (
                <div className="grid gap-4">
                    <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
                        {portraits.slice((current - 1) * PAGE_SIZE, current * PAGE_SIZE).map(({ asset, groupName }) => (
                            <article key={asset.id} className="grid min-w-0 gap-2 rounded-[var(--r-md)] border border-border p-2">
                                <div className="grid aspect-square place-items-center overflow-hidden rounded-[var(--r-sm)] bg-surface-active">
                                    {failedImages.has(asset.id) ? <span className="text-xs">预览不可用</span> : (
                                        <img src={arkPortraitAssetFileUrl(asset.id)} alt={asset.name} loading="lazy" decoding="async" className="size-full object-cover"
                                            onError={() => setFailedImages((ids) => new Set([...ids, asset.id]))} />
                                    )}
                                </div>
                                <strong className="truncate" title={asset.name}>{asset.name}</strong>
                                <span className="truncate text-xs text-foreground/65">{groupName}</span>
                                <Button size="small" disabled={asset.inLibrary || add.isPending || query.isFetching}
                                    loading={add.isPending && add.variables === asset.id} onClick={() => add.mutate(asset.id)}>
                                    {asset.inLibrary ? "已加入素材库" : "加入素材库"}
                                </Button>
                            </article>
                        ))}
                    </div>
                    {portraits.length > PAGE_SIZE && <Pagination current={current} pageSize={PAGE_SIZE} total={portraits.length} showSizeChanger={false} onChange={setPage} />}
                </div>
            )}
        </AppModal>
    );
}
