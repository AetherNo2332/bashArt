import { Html, Line } from "@react-three/drei";
import { useEffect, useRef, useState } from "react";
import { Texture, TextureLoader } from "three";

import { previsAspectValue, resolvePrevisSafeFrame } from "@/lib/canvas/previs/previs-optics";
import { resolvePrevisDisplay } from "@/lib/canvas/previs/previs-recovery";
import type { PrevisAspectRatio, PrevisObject, PrevisVec3 } from "@/types/previs";

/** 竖直标尺：从地面（0 m）到点的高度线、地面落点与高度读数。 */
export function PrevisHeightStem({ point, color, label }: { point: PrevisVec3; color: string; label?: boolean }) {
    if (!(point[1] > 0.02)) return null;
    return (
        <group>
            <Line points={[[point[0], 0.01, point[2]], point]} color={color} lineWidth={1} dashed dashSize={0.12} gapSize={0.08} />
            <mesh rotation={[-Math.PI / 2, 0, 0]} position={[point[0], 0.015, point[2]]}>
                <ringGeometry args={[0.07, 0.11, 20]} />
                <meshBasicMaterial color={color} transparent opacity={0.8} />
            </mesh>
            {label ? (
                <Html center position={[point[0], point[1] + 0.32, point[2]]} zIndexRange={[11, 0]} style={{ pointerEvents: "none", userSelect: "none" }}>
                    <div className="pv-height-label">{point[1].toFixed(2)} m</div>
                </Html>
            ) : null}
        </group>
    );
}

export function PrevisHeightGuide({ base }: { base: PrevisVec3 }) {
    if (!(base[1] > 0.02)) return null;
    return (
        <group userData={{ previsCaptureExclude: true }}>
            <PrevisHeightStem point={base} color="#f0d36a" label />
        </group>
    );
}

/** 人偶模型加载失败时的占位：一根带朝向的柱体，保证场景仍可摆位。 */
export function PrevisMannequinFallback() {
    return (
        <mesh position={[0, 0.9, 0]}>
            <capsuleGeometry args={[0.22, 1.3, 6, 12]} />
            <meshStandardMaterial color="#8a93a0" roughness={0.7} />
        </mesh>
    );
}

export function PrevisBillboard({ object, selected }: { object: PrevisObject; selected: boolean }) {
    // 展示状态带 url 身份：只有与当前 object.url 匹配才交给 material，
    // 这样换 URL 的第一次 render 就卸下旧纹理，随后 cleanup 才 dispose。
    const [loaded, setLoaded] = useState<{ identity: string; value: Texture } | null>(null);
    const identity = object.url || "";
    const texture = resolvePrevisDisplay(loaded, identity);
    useEffect(() => {
        let active = true;
        let owned: Texture | null = null;
        setLoaded(null);
        const loader = new TextureLoader();
        loader.crossOrigin = "anonymous";
        loader.load(
            object.url!,
            (next) => {
                // 晚到的回调：本组件已换 URL 或卸载，直接释放这张纹理。
                if (!active) {
                    next.dispose();
                    return;
                }
                owned = next;
                setLoaded({ identity, value: next });
            },
            undefined,
            () => active && setLoaded(null),
        );
        return () => {
            active = false;
            owned?.dispose();
            owned = null;
        };
    }, [identity, object.url]);
    return (
        <mesh castShadow={object.castShadow}>
            <planeGeometry args={[1.6, 0.9]} />
            <meshBasicMaterial map={texture || undefined} color={texture ? "#ffffff" : selected ? "#ffcc00" : object.color} toneMapped={false} transparent opacity={texture ? 1 : 0.6} />
        </mesh>
    );
}

/** CAM 取景时的画幅安全框：框外压暗，框内即镜头成片。纯 DOM，不参与捕捉。 */
export function PrevisSafeFrameOverlay({ aspectRatio }: { aspectRatio?: PrevisAspectRatio }) {
    const ref = useRef<HTMLDivElement>(null);
    const [box, setBox] = useState({ width: 0, height: 0 });
    useEffect(() => {
        const element = ref.current;
        if (!element) return;
        const observer = new ResizeObserver(([entry]) => setBox({ width: entry.contentRect.width, height: entry.contentRect.height }));
        observer.observe(element);
        return () => observer.disconnect();
    }, []);
    const frame = resolvePrevisSafeFrame(box, previsAspectValue(aspectRatio, box.width / Math.max(box.height, 1)));
    return (
        <div ref={ref} className="pv-safe-frame" aria-hidden>
            {box.width ? <div className="pv-safe-frame__window" style={{ left: frame.left, top: frame.top, width: frame.width, height: frame.height }} /> : null}
        </div>
    );
}
