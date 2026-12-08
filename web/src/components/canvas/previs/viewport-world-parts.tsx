import { useThree } from "@react-three/fiber";
import { useEffect, useRef } from "react";
import { Color, EquirectangularReflectionMapping, SRGBColorSpace, Texture, TextureLoader } from "three";

import type { PrevisEnvironment, PrevisLight } from "@/types/previs";

export function PrevisEnvironmentView({ environment, fallbackColor }: { environment?: PrevisEnvironment; fallbackColor: string }) {
    const { scene, invalidate } = useThree();
    const textureRef = useRef<Texture | null>(null);
    useEffect(() => {
        scene.background = new Color(fallbackColor);
        invalidate();
        const activeEnvironment = environment;
        const url = activeEnvironment?.mode === "panorama" ? activeEnvironment.url : undefined;
        if (!url) return;
        const loader = new TextureLoader();
        let disposed = false;
        loader.load(
            url,
            (texture) => {
                if (disposed) {
                    texture.dispose();
                    return;
                }
                texture.colorSpace = SRGBColorSpace;
                texture.mapping = EquirectangularReflectionMapping;
                texture.center.set(0.5, 0.5);
                texture.rotation = activeEnvironment?.rotationY || 0;
                textureRef.current = texture;
                scene.background = texture;
                invalidate();
            },
            undefined,
            () => {
                if (!disposed) {
                    scene.background = new Color(fallbackColor);
                    invalidate();
                }
            },
        );
        return () => {
            disposed = true;
            if (scene.background === textureRef.current) {
                scene.background = new Color(fallbackColor);
                invalidate();
            }
            textureRef.current?.dispose();
            textureRef.current = null;
        };
    }, [environment?.mode, environment?.rotationY, environment?.url, fallbackColor, invalidate, scene]);
    return null;
}

export function PrevisLightView({ light }: { light: PrevisLight }) {
    const position = light.transform.position;
    if (light.type === "ambient") return <ambientLight color={light.color} intensity={light.intensity} />;
    if (light.type === "point") return <pointLight position={position} color={light.color} intensity={light.intensity} castShadow={light.castShadow} />;
    if (light.type === "spot") return <spotLight position={position} color={light.color} intensity={light.intensity} angle={light.angle} penumbra={light.penumbra} castShadow={light.castShadow} />;
    return <directionalLight position={position} color={light.color} intensity={light.intensity} castShadow={light.castShadow} shadow-mapSize-width={1024} shadow-mapSize-height={1024} />;
}
