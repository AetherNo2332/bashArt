import { CreditSymbol } from "@/constant/credits";
import { cn } from "@/lib/utils";

export function WorkspaceCreditGiftMark({ className }: { className?: string }) {
    return <CreditSymbol className={cn("app-workspace-credit-gift", className)} aria-hidden="true" />;
}
