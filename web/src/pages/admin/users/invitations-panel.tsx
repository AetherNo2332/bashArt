import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input, InputNumber, Popconfirm, Select, Table, Tag } from "antd";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { formatAbsoluteDateTime } from "@/lib/relative-time";
import { createInvitation, invitationPageSize, listInvitations, listInvitationUses, revokeInvitation, type CreateInvitationInput, type Invitation, type InvitationUse } from "@/services/api/invitations";

function invitationStatus(item: Invitation) {
    if (item.revokedAt) return "已撤销";
    if (Date.parse(item.expiresAt) <= Date.now()) return "已过期";
    if (item.usedCount >= item.maxUses) return "已用完";
    return "可使用";
}

export default function InvitationsPanel() {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [page, setPage] = useState(1);
    const [createdCode, setCreatedCode] = useState<string>();
    const [selected, setSelected] = useState<Invitation>();
    const listKey = ["admin-invitations"];
    const invites = useQuery({ queryKey: [...listKey, page], queryFn: () => listInvitations(page), retry: false });
    const create = useMutation({
        mutationFn: async (input: CreateInvitationInput) => {
            const { code } = await createInvitation(input);
            setCreatedCode(code);
        },
        onSuccess: async () => {
            setPage(1);
            await client.invalidateQueries({ queryKey: listKey });
        },
    });
    const revoke = useMutation({
        mutationFn: revokeInvitation,
        onSuccess: () => client.invalidateQueries({ queryKey: listKey }),
    });
    const uses = useQuery({
        queryKey: ["invitation-uses", selected?.id],
        queryFn: () => listInvitationUses(selected!.id),
        enabled: Boolean(selected),
        retry: false,
    });

    const copyCode = async () => {
        if (!createdCode) return;
        try {
            await navigator.clipboard.writeText(createdCode);
            message.success("邀请码已复制");
        } catch {
            message.error("自动复制失败，请选中邀请码手动复制");
        }
    };

    const closeReceipt = () => {
        setCreatedCode(undefined);
        create.reset();
    };

    return (
        <section className="space-y-4" aria-label="邀请码管理">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-sm text-foreground/65">设置邀请码的注册名额和有效期。完整邀请码仅在创建回执中展示。</p>
                <Button onClick={() => void invites.refetch()} loading={invites.isFetching}>
                    刷新
                </Button>
            </div>
            <Form<CreateInvitationInput> layout="vertical" initialValues={{ maxUses: 1, expiresInDays: 7, pricingTier: "standard" }} onFinish={(input) => create.mutate(input)} disabled={create.isPending || Boolean(createdCode)}>
                <div className="grid gap-x-3 sm:grid-cols-2 xl:grid-cols-4">
                    <Form.Item name="label" label="邀请备注" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={120} />
                    </Form.Item>
                    <Form.Item name="maxUses" label="可注册人数" rules={[{ required: true }]}>
                        <InputNumber className="w-full" min={1} max={1000} precision={0} />
                    </Form.Item>
                    <Form.Item name="expiresInDays" label="有效期（天）" rules={[{ required: true }]}>
                        <InputNumber className="w-full" min={1} max={365} precision={0} />
                    </Form.Item>
                    <Form.Item name="pricingTier" label="邀请码类型" rules={[{ required: true }]}>
                        <Select
                            options={[
                                { label: "普通邀请", value: "standard" },
                                { label: "特邀身份", value: "special_invited" },
                            ]}
                        />
                    </Form.Item>
                </div>
                <Button type="primary" htmlType="submit" loading={create.isPending}>
                    生成邀请码
                </Button>
            </Form>
            {create.isError ? <Alert type="error" title={create.error.message} /> : null}
            {revoke.isError ? <Alert type="error" title={revoke.error.message} /> : null}
            {invites.isError ? <Alert type="error" title={invites.error.message} /> : null}
            <Table<Invitation>
                rowKey="id"
                dataSource={invites.data?.items}
                loading={invites.isFetching}
                scroll={{ x: 720 }}
                pagination={{ current: page, pageSize: invitationPageSize, total: invites.data?.total, showSizeChanger: false, onChange: setPage }}
                columns={[
                    { title: "邀请备注", dataIndex: "label" },
                    { title: "类型", render: (_, record) => (record.pricingTier === "special_invited" ? "特邀身份" : "普通邀请") },
                    { title: "已用／名额", render: (_, record) => `${record.usedCount} / ${record.maxUses}` },
                    { title: "到期时间", render: (_, record) => formatAbsoluteDateTime(record.expiresAt) },
                    { title: "状态", render: (_, record) => <Tag>{invitationStatus(record)}</Tag> },
                    {
                        title: "操作",
                        render: (_, record) => (
                            <div className="flex gap-2">
                                <Button size="small" onClick={() => setSelected(record)}>
                                    使用记录
                                </Button>
                                <Popconfirm title="撤销此邀请码？" onConfirm={() => revoke.mutateAsync(record.id)} disabled={Boolean(record.revokedAt) || revoke.isPending}>
                                    <Button size="small" danger disabled={Boolean(record.revokedAt) || revoke.isPending}>
                                        撤销
                                    </Button>
                                </Popconfirm>
                            </div>
                        ),
                    },
                ]}
            />
            <AppModal
                title="邀请码已生成"
                open={Boolean(createdCode)}
                closable={false}
                mask={{ closable: false }}
                keyboard={false}
                footer={
                    <Button type="primary" onClick={closeReceipt}>
                        我已保存
                    </Button>
                }
            >
                {createdCode ? (
                    <div className="space-y-3">
                        <p>关闭后无法再次查看，请先保存完整邀请码。</p>
                        <Input aria-label="完整邀请码" value={createdCode} readOnly onFocus={(event) => event.currentTarget.select()} />
                        <Button onClick={() => void copyCode()}>复制邀请码</Button>
                    </div>
                ) : null}
            </AppModal>
            <AppModal title={selected ? `${selected.label} · 使用记录` : "邀请码使用记录"} open={Boolean(selected)} onCancel={() => setSelected(undefined)} footer={null}>
                {uses.isError ? <Alert type="error" title={uses.error.message} action={<Button onClick={() => void uses.refetch()}>重试</Button>} /> : null}
                <Table<InvitationUse>
                    size="small"
                    rowKey="id"
                    loading={uses.isFetching}
                    dataSource={uses.data}
                    columns={[
                        { title: "用户 ID", dataIndex: "userId" },
                        { title: "注册时间", render: (_, row) => formatAbsoluteDateTime(row.createdAt) },
                    ]}
                />
            </AppModal>
        </section>
    );
}
