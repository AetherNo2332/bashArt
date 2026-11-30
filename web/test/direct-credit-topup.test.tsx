import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { parseTopupAmount, directCreditProduct } from "../src/lib/direct-credit-topup";
import { WalletTopupPanel } from "../src/components/layout/workspace-wallet-topup";

test("RMB input is converted using exact cents and bounded", () => {
    for (const [input, fen] of [
        ["1", 100],
        ["20", 2000],
        ["6.50", 650],
        ["1.01", 101],
        ["10000", 1000000],
    ] as const) {
        expect(parseTopupAmount(input)).toBe(fen);
        const product = directCreditProduct(fen);
        expect(product.creditsMicrocredits / 1000).toBe(fen * 10);
        expect(product.currency).toBe("CNY");
    }
    for (const input of ["", "0", "0.99", "-10", "1e3", "1.001", "10000.01", "Infinity", " 20", "20元", "1."]) {
        expect(parseTopupAmount(input)).toBeNull();
    }
});

function render(amount: string) {
    const fen = parseTopupAmount(amount);
    return renderToStaticMarkup(
        <WalletTopupPanel
            loading={false}
            products={[]}
            customAmount={amount}
            selectedProduct={fen === null ? undefined : directCreditProduct(fen)}
            paymentOptions={[{ key: "wechat", providerId: "wechat-native", name: "微信支付", icon: "", settlementCurrency: "CNY" }]}
            selectedOptionKey="wechat"
            onSelectProduct={() => {}}
            onSelectOption={() => {}}
            onPay={() => {}}
            creating={false}
            storageGrants={[]}
            onCleanAssets={() => {}}
        />,
    );
}

test("custom amount works without fixed products and shows actual RMB plus Token entitlement", () => {
    const html = render("20");
    expect(html).toContain("充值金额（元）");
    expect(html).toContain("到账 20,000 平台 Token");
    expect(html).toContain("20.00");
    expect(html).not.toContain("在线充值暂不可用");
    expect(html).not.toContain('disabled=""');
});

test("invalid custom amount cannot be paid", () => {
    const html = render("0.01");
    expect(html).toContain("请输入 1～10,000 元");
    expect(html).toContain('disabled=""');
    expect(html).not.toContain("到账");
});
