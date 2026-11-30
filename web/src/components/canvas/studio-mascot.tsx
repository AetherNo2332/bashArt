import { memo, useEffect, useId, useRef, useState, type CSSProperties } from "react";
import workAtlas from "@/assets/studio-agent/xiaozao-work.webp";
import writingAtlas from "@/assets/studio-agent/xiaozao-writing.webp";
import responseAtlas from "@/assets/studio-agent/xiaozao-response.webp";
import { STUDIO_MASCOT_LABELS, type StudioMascotState } from "@/lib/canvas/studio-mascot-state";
import "./studio-mascot.css";

const WORK: Partial<Record<StudioMascotState, number>> = { idle: 0, storyboard: 2, camera: 3, generating: 4, queued: 4, completed: 5 };
const RESPONSE: Partial<Record<StudioMascotState, number>> = { thinking: 0, failed: 1, approval: 2, paused: 3, syncing: 2 };

/** Atlas frames share a decoded texture; animation stays in CSS and sleeps offscreen. */
export const StudioMascot = memo(function StudioMascot({ state = "idle", size = 112, paused = false, decorative = false, className = "" }: { state?: StudioMascotState; size?: number | string; paused?: boolean; decorative?: boolean; className?: string }) {
    const ref = useRef<HTMLSpanElement>(null);
    const clipId = useId().replace(/:/g, "");
    const [visible, setVisible] = useState(true);
    useEffect(() => {
        let inView = true;
        const update = () => setVisible(inView && document.visibilityState !== "hidden");
        const observer =
            typeof IntersectionObserver === "undefined"
                ? null
                : new IntersectionObserver(([entry]) => {
                      inView = entry.isIntersecting;
                      update();
                  });
        if (ref.current) observer?.observe(ref.current);
        document.addEventListener("visibilitychange", update);
        update();
        return () => {
            observer?.disconnect();
            document.removeEventListener("visibilitychange", update);
        };
    }, []);
    const writing = state === "writing";
    const work = WORK[state];
    const index = work ?? RESPONSE[state] ?? 0;
    const columns = work === undefined ? 2 : 3;
    const cellWidth = 1254 / columns;
    const viewBox = work === undefined ? `${(index % 2) * 627} ${Math.floor(index / 2) * 627} 627 627` : `${(index % 3) * cellWidth} ${Math.floor(index / 3) * 627 + 30} ${cellWidth} 555`;
    return (
        <span
            ref={ref}
            className={`studio-mascot ${className}`}
            data-state={state}
            data-paused={paused || !visible ? "true" : undefined}
            role={decorative ? undefined : "img"}
            aria-hidden={decorative || undefined}
            aria-label={decorative ? undefined : `小造：${STUDIO_MASCOT_LABELS[state]}`}
            style={{ width: size, height: size } as CSSProperties}
        >
            <span className="studio-mascot-pose">
                {writing ? (
                    [0, 1, 2, 3].map((frame) => (
                        <svg key={frame} className={`studio-mascot-frame studio-mascot-frame-${frame}`} viewBox={`${(frame % 2) * 627} ${Math.floor(frame / 2) * 627} 627 627`} aria-hidden="true">
                            <defs>
                                <clipPath id={`${clipId}-${frame}`}>
                                    <rect x={(frame % 2) * 627} y={Math.floor(frame / 2) * 627} width="627" height="627" />
                                </clipPath>
                            </defs>
                            <image href={writingAtlas} width="1254" height="1254" clipPath={`url(#${clipId}-${frame})`} />
                        </svg>
                    ))
                ) : (
                    <svg viewBox={viewBox} aria-hidden="true">
                        {/* A square viewport adds letterboxing; clip in atlas coordinates so adjacent cells cannot paint into it. */}
                        <defs>
                            <clipPath id={clipId}>
                                <rect x={(index % columns) * cellWidth} y={Math.floor(index / columns) * 627 + (work === undefined ? 0 : 30)} width={cellWidth} height={work === undefined ? 627 : 555} />
                            </clipPath>
                        </defs>
                        <image href={work === undefined ? responseAtlas : workAtlas} width="1254" height="1254" clipPath={`url(#${clipId})`} />
                    </svg>
                )}
            </span>
            {state === "generating" || state === "queued" ? (
                <span className="studio-mascot-wait" aria-hidden="true">
                    <i />
                    <i />
                    <i />
                </span>
            ) : null}
            {state === "storyboard" ? <span className="studio-mascot-pencil" aria-hidden="true" /> : null}
        </span>
    );
});

export function StudioMascotActivity({ state, paused = false }: { state: StudioMascotState; paused?: boolean }) {
    return (
        <div className="studio-mascot-activity" data-mascot-state={state}>
            <StudioMascot state={state} size={70} paused={paused} decorative />
            <div>
                <strong>
                    小造 <span>STUDIO</span>
                </strong>
                <p aria-live="polite">{STUDIO_MASCOT_LABELS[state]}</p>
            </div>
        </div>
    );
}
