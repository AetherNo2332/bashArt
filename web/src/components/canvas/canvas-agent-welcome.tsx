import { Clapperboard, FileText, Layers3, Orbit, WandSparkles } from "lucide-react";
import { useTranslation } from "react-i18next";
import { DEFAULT_CANVAS_APPEARANCE, agentCopy, studioAgentName, usesBuiltInStudioAvatar, type CanvasAppearance } from "@/lib/canvas/agent-appearance";
import { StudioMascot } from "./studio-mascot";

type AgentWelcomeProps = {
    appearance: CanvasAppearance;
    nodeCount: number | null;
    onChooseSkill?: () => void;
    onDraftPrompt: (prompt: string) => void;
    disabled?: boolean;
};

const draftCards = [
    { id: "story", icon: Clapperboard },
    { id: "review", icon: Layers3 },
    { id: "polish", icon: WandSparkles },
    { id: "storyboard", icon: FileText },
] as const;

export function AgentWelcome({ appearance, nodeCount, onChooseSkill, onDraftPrompt, disabled = false }: AgentWelcomeProps) {
    const { t } = useTranslation();
    const name = studioAgentName(appearance);
    const title = appearance.welcomeTitle === DEFAULT_CANVAS_APPEARANCE.welcomeTitle ? t("canvasA.welcome.studioTitle", { name }) : agentCopy(appearance.welcomeTitle, name);
    const description = appearance.welcomeDescription === DEFAULT_CANVAS_APPEARANCE.welcomeDescription ? t("canvasA.welcome.studioDescription", { name }) : agentCopy(appearance.welcomeDescription, name);
    const reviewHint = nodeCount === null ? t("canvasA.welcome.reviewNoCanvas") : nodeCount > 0 ? t("canvasA.welcome.reviewNodes", { count: nodeCount }) : t("canvasA.welcome.reviewEmpty");

    return (
        <section className="agent-welcome" aria-label={t("canvasA.welcome.label")}>
            <div className="agent-welcome-intro">
                {usesBuiltInStudioAvatar(appearance) ? <StudioMascot size={112} decorative /> : <span className="agent-welcome-orb" aria-hidden="true" />}
                <span className="agent-welcome-kicker">{t("canvasA.welcome.kicker")}</span>
                <h2>{title}</h2>
                <p>{description}</p>
            </div>
            <div className="agent-welcome-actions">
                {onChooseSkill ? (
                    <button type="button" data-agent-welcome-action="skill" onClick={onChooseSkill}>
                        <Orbit aria-hidden="true" />
                        <span>
                            <strong>{t("canvasA.welcome.chooseSkillTitle")}</strong>
                            <small>{t("canvasA.welcome.chooseSkillHint")}</small>
                        </span>
                    </button>
                ) : null}
                {draftCards.map(({ id, icon: Icon }) => (
                    <button type="button" key={id} data-agent-welcome-action={id} disabled={disabled || (id === "review" && !nodeCount)} onClick={() => onDraftPrompt(t(`canvasA.welcome.${id}Draft`))}>
                        <Icon aria-hidden="true" />
                        <span>
                            <strong>{t(`canvasA.welcome.${id}Title`)}</strong>
                            <small>{id === "review" ? reviewHint : t(`canvasA.welcome.${id}Hint`)}</small>
                        </span>
                    </button>
                ))}
            </div>
        </section>
    );
}
