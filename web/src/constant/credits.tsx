import type { ComponentProps } from "react";
import { CircleStar } from "lucide-react";

export { requestCreditCost } from "@/lib/model-pricing";
export { formatPlatformTokens as formatCredits } from "@/lib/platform-tokens";

export function CreditSymbol({ className, ...props }: ComponentProps<"span">) {
    return (
        <span {...props} className={`inline-flex items-center justify-center ${className || ""}`}>
            <CircleStar className="size-[1em] shrink-0" strokeWidth={1.8} aria-hidden="true" />
        </span>
    );
}

export function formatAccountingCredits(value: number, maximumFractionDigits = 6) {
    return (value / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits });
}
