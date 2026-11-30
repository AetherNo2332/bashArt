import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { WalletTopupPanel, topupProductValue } from "../src/components/layout/workspace-wallet-topup";
import { formatCredits, formatAccountingCredits } from "../src/constant/credits";
import { paymentOrderGrantLabel } from "../src/lib/payment-order-grant";
import type { TopupProduct } from "../src/services/api/payments";

test("recharge cards preserve CNY checkout amounts and show platform Tokens", () => {
    const products = [6, 10, 50, 100, 200, 500].map((yuan, index): TopupProduct => ({
        id: `studio-token-${yuan}`,
        name: `${(yuan * 1000).toLocaleString("zh-CN")} 平台 Token`,
        kind: "credits",
        amountFen: yuan * 100,
        currency: "CNY",
        creditsMicrocredits: yuan * 1000000,
        storageBytes: 0,
        storageDurationDays: 0,
        enabled: true,
        sortOrder: index,
        saleStrategy: "unlimited",
        canPurchase: true,
        createdBy: "",
        updatedBy: "",
        createdAt: "",
        updatedAt: "",
    }));
    expect(topupProductValue(products[0])).toBe("6,000 平台 Token");
    expect(paymentOrderGrantLabel({ productKind: "credits", creditsMicrocredits: 6000000 })).toBe("6,000 平台 Token");
    const html = renderToStaticMarkup(
        <WalletTopupPanel
            loading={false}
            products={products}
            paymentOptions={[]}
            selectedProduct={products[0]}
            selectedOptionKey=""
            onSelectProduct={() => {}}
            onSelectOption={() => {}}
            creating={false}
            onPay={() => {}}
            storageGrants={[]}
            onCleanAssets={() => {}}
        />,
    );
    expect(html).toContain("6,000 平台 Token");
    expect(html).toContain("500,000 平台 Token");
    expect(html).toContain("6.00");
    expect(html).toContain("1 元 = 1,000 平台 Token");
    expect(html).not.toContain("在线充值暂不可用");
    // Admin accounting inputs retain their explicitly labelled ledger unit.
    expect(formatAccountingCredits(6500000)).toBe("6.5");
    expect(formatCredits(6500000)).toBe("6,500");
});
