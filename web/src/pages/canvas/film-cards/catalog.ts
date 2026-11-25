import { rollFinish, type Finish, type CardCount } from "./finishes";
import type { MoviePoster } from "./movie-pack";
export const classicPacks = [
    { id: "light", name: "光影手记", subject: "光线与色彩", cover: 2 },
    { id: "camera", name: "镜头漫游", subject: "构图与运动", cover: 6 },
    { id: "sound", name: "片场回声", subject: "声音与叙事", cover: 7 },
] as const;
export const packs = [{ id: "movies", name: "电影海报馆", subject: "电影原版海报", cover: 10 }, { id: "pets", name: "片场萌友", subject: "AI 宠物手绘", cover: 9 }, ...classicPacks] as const;
type ClassicPack = typeof classicPacks[number]["id"];
export type PackId = typeof packs[number]["id"];
export const grades = ["E", "D", "C", "B", "A", "S", "SR", "SS", "SSS"] as const;
const weights = [30, 24, 18, 13, 9, 5, 3, 1.7, .7];
type Frame = readonly [title: string, prompt: string, art: number];
const frames: Record<ClassicPack, Frame[]> = {
    light: [
        ["一格晨光", "让窗帘先进入光里，人物在第二次摆动时才入画。", 2],
        ["雨夜显影", "让一辆车驶过街口，只用湿地上的反光交代它的方向。", 1],
        ["薄雾分层", "把人物放进拱门最远处，用两层不同亮度的雾交代距离。", 0],
        ["水面碎银", "让波纹把光投到静止的肩背上，由光完成这一镜的运动。", 3],
        ["落日留白", "让人物向落日的反方向走，保留大片温暖的负空间。", 4],
        ["紫色暗场", "侧光只勾出舞者指尖，等动作停住再露出面孔。", 5],
        ["金属的呼吸", "用一道窄光掠过镜筒，最后停在玻璃的一点金色反光。", 6],
        ["散场余光", "让光束越过一排空座椅，最后照亮唯一被放下的椅背。", 7],
        ["日冕", "让山脊保持剪影，曝光追随天光，等亮边重新出现才切镜。", 8],
    ],
    camera: [
        ["静候入画", "固定广角，先给空拱门两秒，再让人物从远景横穿。", 0],
        ["隔窗而过", "把焦点停在雨滴上，车厢里的人影经过时再缓慢移焦。", 1],
        ["风的反打", "先看被风吹起的帘角，再反打人物追随它的视线。", 2],
        ["越过水线", "低机位贴着水面跟随一次划水，在手臂出水时切近景。", 3],
        ["地平线以下", "用长焦压近两道沙脊，让旅人从前一层走进后一层。", 4],
        ["停在旋转后", "摄影机绕舞者半圈，人在停下后，镜头再多走半步。", 5],
        ["镜中镜", "从镜片里的倒影开始，后拉揭示正在拍摄它的人。", 6],
        ["最后一排", "从椅背间缓慢横移，借遮挡把一次时间跳跃藏在切点里。", 7],
        ["天地换轴", "从手持的圆形物体匹配切到天体，保持圆心的位置不动。", 8],
    ],
    sound: [
        ["第二声脚步", "让脚步的回声先暴露空间尺度，再切到走廊全景。", 0],
        ["末班车", "画面停在雨窗，发动机声渐远后，留半拍才听见室内底噪。", 1],
        ["布料与风", "把帘布摩擦声放近，窗外交通声放远，维持同一段静默。", 2],
        ["潜入静默", "人物入水的瞬间收掉高频，等她抬头才恢复岸上的声音。", 3],
        ["沙脊来信", "先听见风卷沙粒，再让来者出现在脊线上，台词晚一拍进入。", 4],
        ["呼吸拍点", "让舞者两次换气决定剪点，保留鞋底擦过地面的尾音。", 5],
        ["片门开启", "用摄影机启动声跨过一次黑场，画面亮起后让机械声渐弱。", 6],
        ["空座留声", "保留最后一次椅背弹起的声音，让它在空厅里自然衰减。", 7],
        ["全食之前", "逐层移走远处环境声，只留近处呼吸，在光线恢复时重新铺开。", 8],
    ],
};
export type FilmCard = { id: string; pack: PackId; grade: typeof grades[number]; title: string; prompt: string; art: number; sketch?: string; palette?: number; movie?: MoviePoster };
export const cards = classicPacks.flatMap(pack => frames[pack.id].map(([title, prompt, art], index) => ({
    id: pack.id + "-" + index, pack: pack.id, grade: grades[index], weight: weights[index], title, prompt, art,
})));
export type Draw = { id: string; foil: boolean; finish?: Finish; card?: FilmCard };
export type Receipt = { pack: PackId; draws: Draw[] };
export function openPack(pack: ClassicPack, random = Math.random): Receipt {
    const pool = cards.filter(card => card.pack === pack);
    const draws: Draw[] = [];
    while (draws.length < 5) {
        let roll = random() * pool.reduce((sum, card) => sum + card.weight, 0);
        const index = pool.findIndex(card => (roll -= card.weight) < 0);
        const [card] = pool.splice(index < 0 ? pool.length - 1 : index, 1);
        const foil = random() < .2;
        draws.push({ id: card.id, foil, finish: foil ? rollFinish(card.art >= 1 && card.art <= 6, random) : undefined });
    }
    return { pack, draws };
}
export type Album = { pets?: Record<string, FilmCard>; movies?: Record<string, FilmCard>; counts: Record<string, CardCount>; opened: Partial<Record<PackId, number>>; last?: Receipt };
export const emptyAlbum = (): Album => ({ counts: {}, opened: {} });
export function collect(album: Album, receipt: Receipt): Album {
    const counts = { ...album.counts };
    const pets = receipt.pack === "pets" ? { ...album.pets } : album.pets;
    const movies = receipt.pack === "movies" ? { ...album.movies } : album.movies;
    for (const draw of receipt.draws) {
        if (movies && draw.card?.movie) movies[draw.id] = draw.card;
        if (receipt.pack === "pets" && pets && draw.card) pets[draw.id] = draw.card;
        const old = counts[draw.id];
        const variants = { ...old?.finishes };
        if (draw.foil) {
            const finish = draw.finish ?? "holo";
            variants[finish] = (variants[finish] ?? 0) + 1;
        }
        counts[draw.id] = { ...(Object.keys(variants).length ? { finishes: variants } : {}), total: (old?.total ?? 0) + 1, foils: (old?.foils ?? 0) + Number(draw.foil) };
    }
    return { movies, pets, counts, opened: { ...album.opened, [receipt.pack]: (album.opened[receipt.pack] ?? 0) + 1 }, last: receipt };
}
