import "@/i18n";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { getWelcomeAvailability } from "@/services/api/welcome";
import WelcomePage from "@/pages/welcome";
import { translate } from "@/i18n";

// R2: 与 main.tsx 共享同一 key；独立加载本入口（无 main.tsx 缓存）时回退到直接请求。
const WELCOME_AVAILABILITY_KEY = "__yingceWelcomeAvailabilityPromise";

async function renderWelcome() {
    try {
        const cached = Reflect.get(window, WELCOME_AVAILABILITY_KEY) as ReturnType<typeof getWelcomeAvailability> | undefined;
        const { welcomeEnabled } = await (cached ?? getWelcomeAvailability());
        if (welcomeEnabled !== true) {
            window.location.replace("/");
            return;
        }
        createRoot(document.getElementById("root")!).render(
            <StrictMode>
                <WelcomePage />
            </StrictMode>,
        );
    } catch (error) {
        console.error("Welcome page initialization failed", error);
        createRoot(document.getElementById("root")!).render(
            <main role="alert">
                <p>{translate("account.welcome.openFailed")}</p>
                <button onClick={() => window.location.reload()}>{translate("common.retry")}</button>
                <a href="/">{translate("auth.backHome")}</a>
            </main>,
        );
    }
}

void renderWelcome();
