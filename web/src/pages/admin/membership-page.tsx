import { App, Button, Form, Input, Select, Switch, Table, Tag } from "antd";
import { Plus, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { AdminPageFrame } from "./components/admin-shell";
import { AdminDrawer } from "./ui/overlays";
import { getMembershipContent, listMembershipContents, membershipTierName, saveMembershipContent, type MembershipContent, type MembershipContentInput } from "@/services/api/membership";

export default function AdminMembershipPage() {
    const { message } = App.useApp();
    const [items, setItems] = useState<MembershipContent[]>([]);
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [editing, setEditing] = useState<MembershipContent | null | undefined>();
    const [form] = Form.useForm<MembershipContentInput>();
    const refresh = useCallback(async () => {
        setLoading(true);
        try {
            setItems((await listMembershipContents(true)).contents);
        } catch (e) {
            message.error(e instanceof Error ? e.message : "加载失败");
        } finally {
            setLoading(false);
        }
    }, [message]);
    useEffect(() => {
        void refresh();
    }, [refresh]);
    const edit = async (item?: MembershipContent) => {
        try {
            const detail = item ? await getMembershipContent(item.id) : null;
            form.resetFields();
            form.setFieldsValue(detail ? { title: detail.title, summary: detail.summary, tier: detail.tier, content: detail.content, enabled: detail.enabled } : { tier: "creator", enabled: false });
            setEditing(item || null);
        } catch (e) {
            message.error(e instanceof Error ? e.message : "读取失败");
        }
    };
    const save = async () => {
        const input = await form.validateFields();
        setSaving(true);
        try {
            await saveMembershipContent(input, editing?.id);
            setEditing(undefined);
            message.success("会员内容已保存");
            await refresh();
        } catch (e) {
            message.error(e instanceof Error ? e.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };
    return (
        <AdminPageFrame
            title="会员内容"
            description="发布会员专属的创作方法、提示词和文本模板；正文由服务器校验权限后提供"
            scroll
            actions={
                <>
                    <Button loading={loading} icon={<RefreshCw size={15} />} onClick={() => void refresh()}>
                        刷新
                    </Button>
                    <Button type="primary" icon={<Plus size={15} />} onClick={() => void edit()}>
                        新增内容
                    </Button>
                </>
            }
        >
            <p className="my-5 text-sm opacity-60">标题与简介会向登录用户展示，会员正文不会出现在内容列表中。管理员可以预览草稿。套餐价格、有效期和支付渠道请在“支付充值”中管理。</p>
            <Table
                rowKey="id"
                loading={loading}
                dataSource={items}
                pagination={{ pageSize: 20 }}
                scroll={{ x: 700 }}
                locale={{ emptyText: "尚未添加会员内容" }}
                columns={[
                    { title: "标题", dataIndex: "title" },
                    { title: "等级", dataIndex: "tier", render: (t) => membershipTierName(t) },
                    { title: "状态", dataIndex: "enabled", render: (v) => <Tag color={v ? "green" : undefined}>{v ? "已发布" : "草稿"}</Tag> },
                    { title: "更新时间", dataIndex: "updatedAt", render: (v) => new Date(v).toLocaleString("zh-CN") },
                    { title: "操作", render: (_, item) => <Button onClick={() => void edit(item)}>编辑与预览</Button> },
                ]}
            />
            <AdminDrawer
                title={editing ? "编辑会员内容" : "新增会员内容"}
                size={760}
                forceRender
                destroyOnHidden={false}
                open={editing !== undefined}
                onClose={() => setEditing(undefined)}
                extra={
                    <Button type="primary" loading={saving} onClick={() => void save()}>
                        保存
                    </Button>
                }
            >
                <Form form={form} layout="vertical">
                    <Form.Item name="title" label="标题" rules={[{ required: true, max: 120 }]}>
                        <Input />
                    </Form.Item>
                    <Form.Item name="summary" label="公开简介" extra="非会员也可以看到，请勿放入付费正文。" rules={[{ max: 500 }]}>
                        <Input.TextArea rows={3} />
                    </Form.Item>
                    <Form.Item name="tier" label="最低会员等级" rules={[{ required: true }]}>
                        <Select
                            options={[
                                { value: "creator", label: "创作会员及以上" },
                                { value: "pro", label: "仅专业会员" },
                            ]}
                        />
                    </Form.Item>
                    <Form.Item
                        name="content"
                        label="会员正文"
                        extra="纯文本模板，最大 200 KB；正文不会作为公开文件上传。"
                        rules={[{ required: true }, { validator: (_, value) => (new TextEncoder().encode(value || "").length <= 200000 ? Promise.resolve() : Promise.reject(new Error("正文超过 200 KB"))) }]}
                    >
                        <Input.TextArea rows={18} />
                    </Form.Item>
                    <Form.Item name="enabled" label="发布内容" valuePropName="checked">
                        <Switch />
                    </Form.Item>
                </Form>
            </AdminDrawer>
        </AdminPageFrame>
    );
}
