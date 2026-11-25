import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent, type CSSProperties } from "react";
import { Modal } from "antd";
import { BookOpen, Check, ChevronLeft, ChevronRight, Copy, Layers3, Sparkles, ZoomIn } from "lucide-react";
import { cards, grades, openPack, packs, type Album, type Draw, type FilmCard, type PackId, type Receipt } from "./catalog";
import { packReceipts, storedAlbum } from "./album-store";
import { FoilOrbit } from "./foil-orbit";
import { movieCount } from "./movie-library";
import { MovieArt } from "./movie-art";
import { collectedFinishes, finishNames, type Finish } from "./finishes";
import "./film-card-desk.css";
import "./foil.css";

type Tab = "packs" | "album";
const artUrl = (frame: number) => frame === 10 ? "/film-cards/movies/cover.webp" : frame === 9 ? "/film-cards/pet-cover.jpg" : "/film-cards/frame-" + frame + ".jpg";
const artStyle = (frame: number) => ({ "--still": "url(" + artUrl(frame) + ")" } as CSSProperties);
function reflect(element: HTMLElement, x: number, y: number) {
    element.style.setProperty("--fx", x + "%");
    element.style.setProperty("--fy", y + "%");
    const print = element.closest<HTMLElement>(".fc-viewer-print");
    print?.style.setProperty("--tilt-x", (50 - y) * .09 + "deg");
    print?.style.setProperty("--tilt-y", (x - 50) * .12 + "deg");
}
function angle(event: PointerEvent<HTMLElement>) {
    const element = event.currentTarget;
    const bounds = element.getBoundingClientRect();
    reflect(element, Math.max(0, Math.min(100, (event.clientX - bounds.left) / bounds.width * 100)),
        Math.max(0, Math.min(100, (event.clientY - bounds.top) / bounds.height * 100)));
}
function Face({ card, foil, finish = "holo", copies }: { card: FilmCard; foil: boolean; finish?: Finish; copies?: number }) {
    const selective = foil && (finish === "whiteink" || finish === "reverse");
    const style = artStyle(card.art);
    if (selective) {
        const mask = card.sketch
            ? "data:image/svg+xml," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><defs><mask id="m"><rect width="100" height="100" fill="white"/><path d="' + card.sketch + '" fill="black" stroke="black" stroke-width="2"/></mask></defs><rect width="100" height="100" fill="white" mask="url(#m)"/></svg>')
            : "/film-cards/movies/masks/" + (card.movie?.id ?? "frame-" + card.art) + ".png";
        Object.assign(style, { "--protect": 'url("' + mask + '")' });
    }
    const layer = foil && <span className="fc-film" data-finish={finish} aria-hidden="true"/>;
    return <span className={"fc-face" + (card.sketch ? " fc-pet tone-" + card.palette : "") + (card.movie ? " fc-movie" : "") + (foil ? " is-foil" : "")} style={style}
        onPointerDown={foil ? angle : undefined} onPointerMove={foil ? angle : undefined}>
        {card.movie ? <span className="fc-movie-window"><MovieArt key={card.id} movie={card.movie}/>{layer}</span> : layer}
        <span className="fc-face-head"><b>{card.grade}</b>{foil && <span><Sparkles size={12}/> {finishNames[finish]}</span>}</span>
        {card.sketch && <svg className="fc-pet-portrait" viewBox="0 0 100 100" aria-hidden="true"><path d={card.sketch} fill="none" stroke="currentColor" strokeWidth="1.85" strokeLinejoin="round" strokeLinecap="round"/></svg>}
        <span className="fc-face-foot"><strong>{card.title}</strong><small>{copies ? "已收藏 × " + copies : packs.find(p => p.id === card.pack)?.subject}</small></span>
    </span>;
}
type ViewCard = { card: FilmCard; foil: boolean; finish?: Finish; variants?: (Finish | "plain")[]; copies?: number };
function CardViewer({ items, initialIndex, close }: { items: ViewCard[]; initialIndex: number; close: () => void }) {
    const [index, setIndex] = useState(initialIndex);
    const item = items[index];
    const { card, copies } = item;
    const [variant, setVariant] = useState<{ id: string; value: Finish | "plain" }>();
    const finish = variant?.id === card.id ? variant.value : (item.foil ? item.finish ?? "holo" : "plain");
    const foil = finish !== "plain";
    const print = useRef<HTMLDivElement>(null);
    return <Modal open centered width={660} title="卡片大图" className="film-card-modal fc-viewer-modal"
        footer={null} onCancel={close}>
        <div className="fc-viewer" ref={print}>
            {foil ? <FoilOrbit key={card.id + finish} series={packs.find(p=>p.id===card.pack)!.name}>
                <Face card={card} foil finish={finish} copies={copies}/>
            </FoilOrbit> : <div className="fc-viewer-print"><Face key={card.id} card={card} foil={false} copies={copies}/></div>}
            <div className="fc-viewer-notes">
                <p>{packs.find(p => p.id === card.pack)?.name} · {card.grade}{foil ? " · " + finishNames[finish] : ""}</p>
                <h3>{card.title}</h3>
                <p className="fc-viewer-prompt">{card.prompt}</p>
                {card.movie && <small className="fc-credit"><a href={"https://commons.wikimedia.org/wiki/File:" + encodeURIComponent(card.movie.file)} target="_blank" rel="noreferrer">海报原件</a> · {card.movie.licenseUrl ? <a href={card.movie.licenseUrl} target="_blank" rel="noreferrer">{card.movie.license}</a> : card.movie.license} · {card.movie.author} · 本地版经缩放，卡面可能裁切</small>}
                {item.variants && item.variants.length > 1 && <label className="fc-finish-picker">已藏版本 <select value={finish} onChange={e=>setVariant({id:card.id,value:e.target.value as Finish | "plain"})}>{item.variants.map(v=><option key={v} value={v}>{v === "plain" ? "普通版" : finishNames[v]}</option>)}</select></label>}
                {foil && <label className="fc-angle">反光角度 <input key={card.id} type="range" min="0" max="100" defaultValue="48" onChange={e=>{
                    const face = print.current?.querySelector<HTMLElement>(".fc-face");
                    if (face) reflect(face, Number(e.target.value), 100 - Number(e.target.value));
                }}/></label>}
                {items.length > 1 && <nav aria-label="浏览大图">
                    <button type="button" aria-label="上一张卡" disabled={index === 0} onClick={() => setIndex(index - 1)}><ChevronLeft size={20}/></button>
                    <span aria-live="polite">{index + 1} / {items.length}</span>
                    <button type="button" aria-label="下一张卡" disabled={index === items.length - 1} onClick={() => setIndex(index + 1)}><ChevronRight size={20}/></button>
                </nav>}
            </div>
        </div>
    </Modal>;
}
function PackHistory({ owner, pack, total, inspect }: { owner: string; pack: PackId; total: number; inspect: (r: Receipt) => void }) {
    const [limit, setLimit] = useState<number>();
    const [rows, setRows] = useState<{ serial: number; receipt: Receipt }[]>([]);
    const [failed, setFailed] = useState(false);
    const [retry, setRetry] = useState(0);
    useEffect(() => {
        let active = true;
        setFailed(false);
        packReceipts(owner, pack, limit).then(next => {
            if (active) setRows(next);
        }).catch(() => { if (active) setFailed(true); });
        return () => { active = false; };
    }, [owner, pack, limit, total, retry]);
    return <details className="fc-history"><summary>开包记录 · {total} 包</summary>
        {failed ? <button onClick={() => setRetry(v=>v+1)}>重新读取开包记录</button> : rows.map(({serial, receipt}) =>
            <button key={serial} onClick={() => inspect(receipt)}><strong>第 {serial} 包</strong><span>{receipt.draws.map(d=>(d.card ?? cards.find(c=>c.id===d.id))?.grade).join(" · ")}</span><small>查看五张卡</small></button>)}
        {rows.length === 0 && !failed && <p>开包后可在这里回看每一包。</p>}
        {rows.length > 0 && rows[rows.length-1].serial > 1 && <button onClick={() => setLimit(rows[rows.length-1].serial)}>更早的卡包</button>}
        {limit !== undefined && <button onClick={() => setLimit(undefined)}>回到最新</button>}
    </details>;
}
export default function FilmCardDesk({ initialTab, owner, close, onInsert, onCreatePet }: {
    initialTab: Tab;
    owner: string;
    close: () => void;
    onInsert: (card: FilmCard) => void;
    onCreatePet: () => void;
}) {
    const [tab, setTab] = useState<Tab>(initialTab);
    const [album, setAlbum] = useState<Album>();
    const [pack, setPack] = useState<PackId>("movies");
    const [receipt, setReceipt] = useState<Receipt>();
    const [shown, setShown] = useState<string[]>([]);
    const [viewer, setViewer] = useState<{ items: ViewCard[]; initialIndex: number }>();
    const [selected, setSelected] = useState<Draw>();
    const [filter, setFilter] = useState("all");
    const [copied, setCopied] = useState(false);
    const [issue, setIssue] = useState("");
    const [pending, setPending] = useState(false);
    const [visible, setVisible] = useState(30);
    const drawing = useRef<AbortController | null>(null);
    const lock = useRef(false);
    const mounted = useRef(false);
    const revision = useRef(0);
    const load = useCallback(async () => {
        if (lock.current) return;
        const request = ++revision.current;
        try {
            const next = await storedAlbum(owner);
            if (mounted.current && request === revision.current) { setAlbum(next); setIssue(""); }
        } catch { if (mounted.current && request === revision.current) setIssue("无法读取本机卡册，请检查浏览器存储后重试。"); }
    }, [owner]);
    useEffect(() => {
        mounted.current = true; void load();
        window.addEventListener("focus", load);
        return () => { mounted.current = false; drawing.current?.abort(); revision.current++; window.removeEventListener("focus", load); };
    }, [load]);
    const draw = async () => {
        if (lock.current || !album || pack === "pets") return;
        lock.current = true; revision.current++; setPending(true); setIssue("");
        const controller = new AbortController();
        drawing.current = controller;
        let generated = false;
        try {
            const next = pack === "movies" ? await (await import("./movie-pack")).openMoviePack(controller.signal) : openPack(pack);
            controller.signal.throwIfAborted();
            generated = true;
            const saved = await storedAlbum(owner, next);
            if (mounted.current) { setAlbum(saved); setReceipt(next); setShown([]); setSelected(undefined); }
        } catch { if (mounted.current && !controller.signal.aborted) setIssue(generated ? "本包未能保存，请检查浏览器存储后重试。" : "未能开包，请重试。"); }
        finally { drawing.current = null; lock.current = false; if (mounted.current) setPending(false); }
    };
    const choose = (d: Draw) => { setSelected(d); setCopied(false); };
    const switchTab = (next: Tab) => { if (lock.current) return; setTab(next); setSelected(undefined); setIssue(""); void load(); };
    const detail = selected?.card ?? (selected && (album?.pets?.[selected.id] ?? album?.movies?.[selected.id])) ?? cards.find(c => c.id === selected?.id);
    const collected = Object.keys(album?.counts ?? {}).length;
    const series: FilmCard[] = useMemo(() => pack === "pets" ? Object.values(album?.pets ?? {}).reverse() : pack === "movies" ? Object.values(album?.movies ?? {}).reverse() : cards.filter(c=>c.pack===pack), [pack, album]);
    const catalog = series.filter(c => (filter === "all" || (filter === "foil" ? Boolean(album?.counts[c.id]?.foils) : c.grade === filter)));
    function enlarge(draw: Draw) {
        const items: ViewCard[] = tab === "album"
            ? catalog.slice(0, visible).filter(card => album?.counts[card.id]).map(card => {
                const count = album!.counts[card.id];
                const owned = collectedFinishes(count);
                const variants: (Finish | "plain")[] = [...owned];
                if (count.total > count.foils) variants.push("plain");
                return { card, foil: owned.length > 0, finish: owned[0], variants, copies: count.total };
            })
            : (receipt?.draws ?? []).filter(item => shown.includes(item.id)).map(item => ({
                card: item.card ?? cards.find(card => card.id === item.id)!, foil: item.foil, finish: item.finish,
            }));
        const initialIndex = items.findIndex(item => item.card.id === draw.id);
        if (initialIndex < 0) return;
        choose(draw);
        setViewer({ items, initialIndex });
    }
    const current = packs.find(p => p.id === pack)!;
    return <Modal open onCancel={close} footer={null} centered width={900} className="film-card-modal" title="片场灵感卡" keyboard={!viewer} maskClosable={!viewer}>
        <section className="fc-desk" onKeyDown={event => { if (event.key !== "Escape" && event.key !== "Tab") event.stopPropagation(); }}>
            <svg width="0" height="0" aria-hidden="true" style={{position:"absolute",pointerEvents:"none"}}><defs>
                <filter id="fc-print-relief" colorInterpolationFilters="sRGB">
                    <feColorMatrix type="luminanceToAlpha" result="height"/>
                    <feDiffuseLighting in="height" surfaceScale="3" diffuseConstant="1" lightingColor="#fff5df" result="raised"><feDistantLight azimuth="230" elevation="42"/></feDiffuseLighting>
                    <feBlend in="SourceGraphic" in2="raised" mode="soft-light"/>
                </filter>
            </defs></svg>
            <nav className="fc-tabs" aria-label="灵感卡视图">
                <button aria-pressed={tab === "packs"} onClick={() => switchTab("packs")}><Layers3 size={16}/>开卡包</button>
                <button aria-pressed={tab === "album"} onClick={() => switchTab("album")}><BookOpen size={16}/>我的卡册 <small>已藏 {collected} 张</small></button>
            </nav>
            {tab === "packs" && !receipt ? <>
                <div className="fc-pack-grid" role="group" aria-label="选择卡包">
                    {packs.map(p => <button key={p.id} className="fc-pack" style={artStyle(p.cover)} disabled={pending} aria-pressed={pack === p.id} onClick={() => setPack(p.id)}>
                        <span className="fc-pack-print"><small>{p.subject}</small><strong>{p.name}</strong><span>{p.id === "pets" ? "画布生图" : "5 张 / 包"}</span></span>
                        {pack === p.id && <i><Check size={15}/></i>}
                    </button>)}
                </div>
                <div className="fc-actions"><span>{pack === "pets" ? "在图片节点选择模型，再提交生成。" : pack === "movies" ? "已收录 " + movieCount.toLocaleString() + " 部电影 · 每包 5 部 · 免费" : "每包 5 张不同灵感卡，免费开启"}</span>
                    {pack === "pets" ? <button className="fc-gold" onClick={onCreatePet}>去画布绘制萌友</button> : <button className="fc-gold" disabled={!album || pending} onClick={draw}>{pending ? "正在开包…" : "拆开「" + current.name + "」"}</button>}
                </div>
                {album?.last && <button className="fc-text" onClick={() => { const last = album.last!; setPack(last.pack); setReceipt(last); setShown(last.draws.map(c=>c.id)); }}>查看上次开包</button>}
            </> : tab === "packs" && receipt ? <>
                <div className="fc-section"><h3>{packs.find(p=>p.id===receipt.pack)?.name}</h3><span aria-live="polite">已翻 {shown.length} / 5 · 已收进卡册</span></div>
                <div className="fc-spread">{receipt.draws.map((d, index) => {
                    const card = d.card ?? cards.find(c=>c.id===d.id)!;
                    const revealed = shown.includes(d.id);
                    return <button key={d.id} className={"fc-card" + (revealed ? " revealed" : "")} aria-label={revealed ? card.title + "，放大查看" : "翻开第 " + (index+1) + " 张卡"} onClick={() => {
                        if (revealed) enlarge(d);
                        else { setShown(list => list.includes(d.id) ? list : [...list, d.id]); choose(d); }
                    }}>
                        {revealed ? <><Face card={card} foil={d.foil} finish={d.finish}/><ZoomIn className="fc-zoom-hint" aria-hidden="true"/></> : <span className="fc-back"><Layers3/><span>点击翻开</span></span>}
                    </button>;
                })}</div>
                <div className="fc-actions"><button className="fc-text" onClick={() => { setReceipt(undefined); setSelected(undefined); }}>返回选包</button>
                    {shown.length < 5 ? <button className="fc-gold" onClick={() => { setShown(receipt.draws.map(d=>d.id)); choose(receipt.draws[0]); }}>全部翻开</button> : <button className="fc-gold" onClick={()=>{setPack(receipt.pack);switchTab("album");}}>查看卡册</button>}
                </div>
            </> : <>
                <div className="fc-album-tools"><div role="group" aria-label="卡册系列">{packs.map(p=><button key={p.id} aria-pressed={p.id===pack} onClick={()=>{setPack(p.id);setVisible(30);setSelected(undefined);}}>{p.name}</button>)}</div>
                    <select aria-label="卡片筛选" value={filter} onChange={e=>{setFilter(e.target.value);setVisible(30);setSelected(undefined);}}><option value="all">全部等级</option><option value="foil">仅已获闪卡</option>{grades.map(g=><option key={g}>{g}</option>)}</select>
                </div>
                <div className="fc-section"><h3>{current.name}</h3><span>已开 {album?.opened[pack] ?? 0} 包 · 已集 {series.filter(c=>album?.counts[c.id]).length}{pack === "pets" ? " 张 · 持续生成" : pack === "movies" ? " / " + movieCount.toLocaleString() + " 张海报" : " / 9 张"}</span></div>
                <div className="fc-shelf">{catalog.slice(0,visible).map(card=>{
                    const count=album?.counts[card.id];
                    return count ? <button key={card.id} className="fc-card" aria-label={card.title + "，放大查看"} onClick={()=>enlarge({id:card.id,foil:count.foils>0})}><Face card={card} foil={count.foils>0} finish={collectedFinishes(count)[0]} copies={count.total}/><ZoomIn className="fc-zoom-hint" aria-hidden="true"/></button>
                        : <div key={card.id} className="fc-slot"><b>{card.grade}</b><Layers3 size={21}/><small>尚未收集</small></div>;
                })}</div>
                {visible < catalog.length && <button className="fc-text" onClick={()=>setVisible(n=>n+30)}>查看更多收藏</button>}
                {!catalog.length && <p>{filter === "all" ? "打开「" + current.name + "」，将第一组卡收入卡册。" : "还没有符合筛选条件的卡片。"}</p>}
                <PackHistory key={pack} owner={owner} pack={pack} total={album?.opened[pack] ?? 0} inspect={r=>{setReceipt(r);setShown(r.draws.map(d=>d.id));setSelected(undefined);setTab("packs");}} />
                <small className="fc-note">卡册按账号保存在当前浏览器。</small>
            </>}
            {detail && <div className="fc-inspiration" aria-live="polite"><div><strong>{detail.title}</strong><p>{detail.prompt}</p></div>
                <button className="fc-text" onClick={async()=>{try{await navigator.clipboard.writeText(detail.prompt);setCopied(true);}catch{setIssue("请选择灵感文字复制。");}}}>{copied ? <Check size={15}/> : <Copy size={15}/>} {copied ? "已复制" : "复制灵感"}</button>
                <button className="fc-gold" onClick={() => onInsert(detail)}>插入画布</button>
            </div>}
            {issue && <p role="alert">{issue} {!album && <button onClick={load}>重试</button>}</p>}
        </section>
        {viewer && <CardViewer {...viewer} close={() => setViewer(undefined)}/>}
    </Modal>;
}
