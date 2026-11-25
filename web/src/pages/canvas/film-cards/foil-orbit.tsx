import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { Aperture, Pause, Play, RotateCcw } from "lucide-react";

export function FoilOrbit({ children, series }: { children: ReactNode; series: string }) {
    const object = useRef<HTMLDivElement>(null);
    const pose = useRef({ yaw: 0, pitch: 0 });
    const drag = useRef<{ id: number; x: number; y: number } | undefined>(undefined);
    const [auto, setAuto] = useState(false);
    function rotate(yaw: number, pitch: number) {
        const body = object.current;
        if (!body) return;
        pose.current = { yaw: yaw % 360, pitch: pitch % 360 };
        body.style.transform = "rotateX(" + pitch + "deg) rotateY(" + yaw + "deg)";
        const radians = Math.PI / 180;
        const lightX = 50 + 48 * Math.sin(yaw * radians);
        const lightY = 46 + 42 * Math.sin(pitch * radians + yaw * radians * .5);
        body.style.setProperty("--fx", lightX + "%");
        body.style.setProperty("--fy", lightY + "%");
        const face = body.querySelector<HTMLElement>(".fc-face");
        face?.style.removeProperty("--fx");
        face?.style.removeProperty("--fy");
    }
    useEffect(() => {
        if (!auto) return;
        let frame = 0, previous = 0;
        const tick = (now: number) => {
            if (previous) rotate(pose.current.yaw + Math.min(now - previous, 50) * .035, pose.current.pitch);
            previous = now;
            frame = requestAnimationFrame(tick);
        };
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
    }, [auto]);
    function start(event: PointerEvent<HTMLDivElement>) {
        if (!event.isPrimary || event.button !== 0) return;
        setAuto(false);
        event.currentTarget.focus({preventScroll:true});
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = {id:event.pointerId, x:event.clientX, y:event.clientY};
    }
    function move(event: PointerEvent<HTMLDivElement>) {
        const last = drag.current;
        if (!last || last.id !== event.pointerId) return;
        const scale = 250 / Math.max(120, event.currentTarget.clientWidth);
        rotate(pose.current.yaw + (event.clientX-last.x)*scale, pose.current.pitch - (event.clientY-last.y)*scale);
        drag.current = {id:last.id,x:event.clientX,y:event.clientY};
    }
    function key(event: KeyboardEvent) {
        const step: Record<string,[number,number]> = { ArrowLeft:[-15,0], ArrowRight:[15,0], ArrowUp:[0,15], ArrowDown:[0,-15], Home:[0,0] };
        const delta = step[event.key];
        if (!delta) return;
        event.preventDefault(); event.stopPropagation(); setAuto(false);
        if (event.key === "Home") rotate(0,0);
        else rotate(pose.current.yaw + delta[0], pose.current.pitch + delta[1]);
    }
    return <div className="fc-orbit">
        <div className="fc-orbit-stage" role="group" aria-label="360° 查看闪卡，拖动或按方向键旋转" tabIndex={0}
            onKeyDown={key} onPointerDown={start} onPointerMove={move}
            onLostPointerCapture={()=>{drag.current=undefined;}} onPointerCancel={()=>{drag.current=undefined;}}>
            <div className="fc-orbit-object" ref={object}>
                <div className="fc-orbit-front">{children}</div>
                <div className="fc-orbit-back" aria-hidden="true"><span>STUDIO</span><Aperture/><strong>{series}</strong></div>
                <i className="fc-edge-left"/><i className="fc-edge-right"/><i className="fc-edge-top"/><i className="fc-edge-bottom"/>
            </div>
        </div>
        <div className="fc-orbit-tools"><span>360° · 拖动旋转</span>
            <button type="button" aria-pressed={auto} onClick={()=>setAuto(v=>!v)}>{auto ? <Pause size={14}/> : <Play size={14}/>} {auto ? "暂停" : "自动环绕"}</button>
            <button type="button" onClick={()=>{setAuto(false);rotate(0,0);}}><RotateCcw size={14}/> 回正</button>
        </div>
    </div>;
}
