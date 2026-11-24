import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { ArrowLeft, ArrowRight, ArrowUpRight, Play, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { LanguageMenu } from "@/components/layout/language-menu";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useAuthDialogStore } from "@/stores/use-auth-dialog-store";
import { useUserStore } from "@/stores/use-user-store";
import { SiteComplianceFooter } from "@/components/layout/site-compliance-footer";
import { useCoverFilmEnabled } from "./use-cover-film-enabled";
import "./studio-video-home.css";

const films = [
    { nameKey: "home.films.dragon", src: "/studio-cover/premiere/dragon-orbit.mp4", poster: "/studio-cover/premiere/dragon-orbit.jpg" },
    { nameKey: "home.films.whale", src: "/studio-cover/premiere/whale.mp4", poster: "/studio-cover/premiere/whale.jpg" },
] as const;

export default function StudioVideoHome() {
    const { t } = useTranslation();
    const user = useUserStore((state) => state.user);
    const authOpen = useAuthDialogStore((state) => state.open);
    const { openAuth } = useAuthEntry();
    const navigate = useNavigate();
    const motionEnabled = useCoverFilmEnabled();
    const [index, setIndex] = useState(0);
    const [visibleIndex, setVisibleIndex] = useState(0);
    const [modalIndex, setModalIndex] = useState(0);
    const [viewing, setViewing] = useState(false);
    const [pageVisible, setPageVisible] = useState(!document.hidden);
    const [playbackError, setPlaybackError] = useState(false);
    const failedFilms = useRef(new Set<number>());
    const videos = useRef<Array<HTMLVideoElement | null>>([]);
    const dialog = useRef<HTMLDialogElement>(null);
    const fullVideo = useRef<HTMLVideoElement>(null);
    const watchButton = useRef<HTMLButtonElement>(null);
    const blocked = viewing || authOpen || !pageVisible;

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

    useEffect(() => {
        const video = fullVideo.current;
        if (!video) return;
        if (!viewing || !pageVisible) {
            video.pause();
            return;
        }
        void video.play().catch(() => {
            /* Native controls remain available if autoplay is denied. */
        });
    }, [viewing, modalIndex, pageVisible]);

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
    const failFilm = (failedIndex: number) => {
        failedFilms.current.add(failedIndex);
        if (failedFilms.current.size === films.length) {
            setPlaybackError(true);
            return;
        }
        if (failedIndex === index) setIndex((index + 1) % films.length);
    };
    const watch = () => {
        videos.current.forEach((video) => video?.pause());
        setModalIndex(index);
        setViewing(true);
        dialog.current?.showModal();
    };
    const closeFilm = () => {
        fullVideo.current?.pause();
        setViewing(false);
        watchButton.current?.focus();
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
                    preload={motionEnabled ? (i === 0 ? "auto" : "metadata") : "none"}
                    aria-hidden="true"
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
                <nav aria-label={t("home.nav.label")}>
                    <Link to="/canvas">{t("home.nav.canvas")}</Link>
                    <LanguageMenu variant="auth" className="svh-language" />
                    {user ? (
                        <Link className="svh-account" to="/settings">
                            {t("home.nav.account")} <ArrowUpRight size={16} aria-hidden="true" />
                        </Link>
                    ) : (
                        <button className="svh-account" onClick={begin}>
                            {t("home.nav.signIn")} <ArrowUpRight size={16} aria-hidden="true" />
                        </button>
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
                    <button className="svh-secondary" ref={watchButton} onClick={watch}>
                        <Play size={15} aria-hidden="true" />
                        {t("home.actions.watch")}
                    </button>
                </div>
                {playbackError && (
                    <p className="svh-status" role="status">
                        {t("home.status.playbackFailed")}
                    </p>
                )}
            </section>
            <SiteComplianceFooter className="svh-footer" />
            <dialog
                className="svh-player"
                ref={dialog}
                aria-label={t("home.player.label")}
                onClose={closeFilm}
                onClick={(event) => {
                    if (event.target !== event.currentTarget) return;
                    const box = event.currentTarget.getBoundingClientRect();
                    if (event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom) event.currentTarget.close();
                }}
            >
                <header>
                    <p>{t(films[modalIndex].nameKey)}</p>
                    <div>
                        <button aria-label={t("home.player.previous")} onClick={() => setModalIndex((modalIndex + films.length - 1) % films.length)}>
                            <ArrowLeft size={20} />
                        </button>
                        <button aria-label={t("home.player.next")} onClick={() => setModalIndex((modalIndex + 1) % films.length)}>
                            <ArrowRight size={20} />
                        </button>
                        <button aria-label={t("home.player.close")} onClick={() => dialog.current?.close()}>
                            <X size={20} />
                        </button>
                    </div>
                </header>
                <video ref={fullVideo} src={viewing ? films[modalIndex].src : undefined} poster={films[modalIndex].poster} controls playsInline preload="none" onEnded={() => setModalIndex((modalIndex + 1) % films.length)} />
            </dialog>
        </main>
    );
}
