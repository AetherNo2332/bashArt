export function isGuestWorkspacePath(pathname: string) {
    // "/" 现在是公开的 Studio 落地页，不在工作区外壳内；只有工作台 /create 允许游客访问。
    return pathname === "/create";
}
