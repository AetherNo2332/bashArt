import { Tabs } from "antd";
import { AdminPageFrame } from "../components/admin-shell";
import { useAdminContext } from "../admin-context";
import InvitationsPanel from "./invitations-panel";
import UsersPanel from "./users-panel";

export default function UsersPage() {
    const { updateUserReference } = useAdminContext();
    return (
        <AdminPageFrame title="用户管理" description="账号、角色与状态">
            <Tabs
                className="flex min-h-0 flex-1 flex-col [&_.ant-tabs-content]:h-full [&_.ant-tabs-content-holder]:min-h-0 [&_.ant-tabs-tabpane-active]:flex [&_.ant-tabs-tabpane-active]:h-full [&_.ant-tabs-tabpane-active]:min-h-0 [&_.ant-tabs-tabpane-active]:flex-col"
                items={[
                    { key: "accounts", label: "用户", children: <UsersPanel onUserChanged={updateUserReference} /> },
                    {
                        key: "invitations",
                        label: "邀请码",
                        destroyOnHidden: true,
                        children: (
                            <div className="min-h-0 flex-1 overflow-auto">
                                <InvitationsPanel />
                            </div>
                        ),
                    },
                ]}
            />
        </AdminPageFrame>
    );
}
