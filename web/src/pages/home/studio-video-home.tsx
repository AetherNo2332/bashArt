import { useTranslation } from "react-i18next";
import { LanguageMenu } from "@/components/layout/language-menu";
import { useEffect, useId, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { ArrowUpRight, Clapperboard, FolderOpen, Image, Video } from "lucide-react";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useAuthDialogStore } from "@/stores/use-auth-dialog-store";
import { useUserStore } from "@/stores/use-user-store";
import { SiteComplianceFooter } from "@/components/layout/site-compliance-footer";
import { useCoverFilmEnabled } from "./use-cover-film-enabled";
import "./studio-video-home.css";

const films = [
    { src: "/assets/cover-film/dragon-orbit-96590bed103a.mp4", poster: "/studio-cover/premiere/dragon-orbit.jpg" },
    { src: "/assets/cover-film/whale-327bf544ab86.mp4", poster: "/studio-cover/premiere/whale.jpg" },
] as const;

const canvasFeatures = [
    { key: "script", name: "分镜脚本", icon: Clapperboard, description: "把剧本拆成镜头，逐镜编排景别、运镜和台词。", path: "/canvas" },
    { key: "image", name: "图片生成", icon: Image, description: "结合提示词与参考图，生成角色、场景和分镜画面。", path: "/toolbox/image", flag: "imageWorkbenchEnabled" },
    { key: "video", name: "视频生成", icon: Video, description: "将提示词、首帧或参考素材转成视频镜头。", path: "/toolbox/video", flag: "videoWorkbenchEnabled" },
    { key: "assets", name: "素材库", icon: FolderOpen, description: "管理图片、视频和音频，随时插入画布。", path: "/assets" },
] as const;

export default function StudioVideoHome() {
    const { t } = useTranslation();
    const user = useUserStore((state) => state.user);
    const featureAvailability = useUserStore((state) => state.features);
    const featureDescriptionId = useId();
    const authOpen = useAuthDialogStore((state) => state.open);
    const { openAuth } = useAuthEntry();
    const navigate = useNavigate();
    const motionEnabled = useCoverFilmEnabled();
    const [index, setIndex] = useState(0);
    const [visibleIndex, setVisibleIndex] = useState(0);
    const [pageVisible, setPageVisible] = useState(!document.hidden);
    const [playbackError, setPlaybackError] = useState(false);
    const failedFilms = useRef(new Set<number>());
    const warmedFilms = useRef(new Set<number>());
    const videos = useRef<Array<HTMLVideoElement | null>>([]);
    const blocked = authOpen || !pageVisible;

    useEffect(() => {
        const update = () => setPageVisible(!document.hidden);
        document.addEventListener("visibilitychange", update);
        return () => document.removeEventListener("visibilitychange", update);
    }, []);

    useEffect(() => {
        let cancelled = false;
        const video = videos.current[index];
        videos.current.forEach((item) => item?.pause());
        if (!video || blocked || !motionEnabled) return;
        if (video.ended) {
            video.currentTime = 0;
            setIndex((index + 1) % films.length);
            return;
        }
        void video
            .play()
            .then(() => {
                if (!cancelled) {
                    setVisibleIndex(index);
                    setPlaybackError(false);
                }
            })
            .catch((error: unknown) => {
                if (!cancelled && error instanceof DOMException && error.name !== "AbortError" && error.name !== "NotAllowedError") setPlaybackError(true);
            });
        return () => {
            cancelled = true;
            video.pause();
        };
    }, [index, blocked, motionEnabled]);

    const begin = () => {
        if (user) void navigate("/canvas");
        else openAuth({ next: "/canvas", preferDialog: true });
    };
    const advance = () => {
        const next = (index + 1) % films.length;
        if (failedFilms.current.has(next)) {
            const video = videos.current[index];
            if (video) {
                video.currentTime = 0;
                void video.play().catch(() => setPlaybackError(true));
            }
        } else {
            const video = videos.current[next];
            if (video) video.currentTime = 0;
            setIndex(next);
        }
    };
    const filmPlaying = (playingIndex: number) => {
        if (playingIndex !== index || blocked || !motionEnabled) return;
        // Keep the previous frame visible until the new video actually plays.
        setVisibleIndex(playingIndex);
        setPlaybackError(false);
        const next = (playingIndex + 1) % films.length;
        const upcoming = videos.current[next];
        // Start the next download only after first playback; never reload a warm clip.
        if (upcoming && !warmedFilms.current.has(next) && !failedFilms.current.has(next)) {
            warmedFilms.current.add(next);
            upcoming.preload = "auto";
            upcoming.load();
        }
    };
    const failFilm = (failedIndex: number) => {
        failedFilms.current.add(failedIndex);
        if (failedFilms.current.size === films.length) {
            setPlaybackError(true);
            return;
        }
        if (failedIndex === index) setIndex((index + 1) % films.length);
    };

    return (
        <main className="studio-video-home">
            <img className="svh-poster" src={films[visibleIndex].poster} alt="" />
            {films.map((film, i) => (
                <video
                    key={film.src}
                    ref={(element) => {
                        videos.current[i] = element;
                    }}
                    className={`svh-film${visibleIndex === i ? " is-visible" : ""}`}
                    src={film.src}
                    poster={film.poster}
                    muted
                    playsInline
                    preload={motionEnabled ? (i === index || warmedFilms.current.has(i) ? "auto" : "none") : "none"}
                    aria-hidden="true"
                    onPlaying={() => filmPlaying(i)}
                    onEnded={() => {
                        if (i === index) advance();
                    }}
                    onError={() => failFilm(i)}
                />
            ))}
            <div className="svh-scrim" aria-hidden="true" />
            <header className="svh-header">
                <Link className="svh-brand" to="/" aria-label={t("home.brand.aria")}>
                    Studio
                </Link>
                <nav className="svh-features" aria-label={t("home.features.label", "画布功能")}>
                    {canvasFeatures.map((feature, i) => {
                        const useCanvas = "flag" in feature && !featureAvailability[feature.flag];
                        const path = useCanvas ? "/canvas" : feature.path;
                        const descriptionId = featureDescriptionId + i;
                        const label = (
                            <>
                                <feature.icon size={16} aria-hidden="true" />
                                {t(`home.features.${feature.key}.name`, feature.name)}
                            </>
                        );
                        return (
                            <div className="svh-feature" key={feature.key}>
                                {user ? (
                                    <Link className="svh-feature-control" to={path} aria-describedby={descriptionId}>
                                        {label}
                                    </Link>
                                ) : (
                                    <button className="svh-feature-control" type="button" aria-describedby={descriptionId} onClick={() => openAuth({ next: path, preferDialog: true })}>
                                        {label}
                                    </button>
                                )}
                                <div className="svh-feature-panel" id={descriptionId} role="tooltip">
                                    {t(`home.features.${feature.key}.description`, feature.description)}
                                </div>
                            </div>
                        );
                    })}
                </nav>
                <nav className="svh-navigation" aria-label={t("home.nav.label")}>
                    <LanguageMenu variant="auth" className="svh-language" />
                    {user ? (
                        <Link className="svh-account" to="/canvas">
                            {t("home.nav.myCanvas", "我的画布")} <ArrowUpRight size={16} aria-hidden="true" />
                        </Link>
                    ) : (
                        <>
                            <Link to="/canvas">{t("home.nav.canvas")}</Link>
                            <button className="svh-account" onClick={begin}>
                                {t("home.nav.signIn")} <ArrowUpRight size={16} aria-hidden="true" />
                            </button>
                        </>
                    )}
                </nav>
            </header>
            <section className="svh-hero" aria-label={t("home.hero.sectionLabel")}>
                <h1 aria-label={t("home.hero.titleAria")}>
                    <span>
                        {t("home.hero.titleLine1")}
                        <span className="svh-pause">{t("home.hero.titlePause")}</span>
                    </span>
                    <span>{t("home.hero.titleLine2")}</span>
                </h1>
                <p className="svh-description">
                    {t("home.hero.descriptionLine1")}
                    <br className="svh-mobile-break" />
                    {t("home.hero.descriptionLine2")}
                </p>
                <div className="svh-actions">
                    <button className="svh-primary" onClick={begin}>
                        {t("home.actions.start")} <ArrowUpRight size={19} aria-hidden="true" />
                    </button>
                </div>
                {playbackError && (
                    <p className="svh-status" role="status">
                        {t("home.status.playbackFailed")}
                    </p>
                )}
            </section>
            <SiteComplianceFooter className="svh-footer" />
        </main>
    );
}
