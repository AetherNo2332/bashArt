import { grades, type FilmCard, type Receipt } from "./catalog";
import { rollFinish } from "./finishes";

export type MoviePoster = { id: string; title: string; file: string; author: string; license: string; licenseUrl: string; masked: boolean };
let library: MoviePoster[] | undefined;
const prompts = [
    "观察原海报最醒目的明暗交界。尝试只用一盏灯，在下一镜重现这个视觉重心。",
    "按第一眼、第二眼和最后一眼的顺序读这张海报，把三个落点写成一组镜头。",
    "从海报里选两种主色，分别留给前景和远景，再用一道轮廓光把它们分开。",
    "沿原海报最强的构图线安排人物运动，让镜头在运动抵达终点时停下。",
    "保留海报里最大的一处留白，用声音交代画外正在发生的事。",
];
export async function openMoviePack(signal: AbortSignal): Promise<Receipt> {
    if (!library) {
        const response = await fetch("/film-cards/movies/catalog.json", { signal });
        if (!response.ok) throw new Error("海报目录暂时无法读取");
        const rows: MoviePoster[] = await response.json();
        if (!Array.isArray(rows) || rows.length < 5) throw new Error("海报目录未就绪");
        library = rows;
    }
    signal.throwIfAborted();
    const pool = [...library];
    function take(pool: MoviePoster[]) {
        const index = Math.floor(Math.random() * pool.length);
        const movie = pool[index];
        pool[index] = pool[pool.length - 1];
        pool.pop();
        return movie;
    }
    const draws = Array.from({ length: 5 }, () => take(pool)).map(movie => {
        const number = Number(movie.id.slice(1));
        const grade = grades[[30,54,72,84,91,95,98,99,100].findIndex(limit => number % 100 < limit)];
        const card: FilmCard = { id: "movie-" + movie.id, pack: "movies", title: movie.title, art: 10, grade,
            movie, prompt: prompts[number % prompts.length] };
        const foil = Math.random() < .2;
        return { id: card.id, card, foil, finish: foil ? rollFinish(movie.masked) : undefined };
    });
    return { pack: "movies", draws };
}
