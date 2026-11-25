import { useState } from "react";
import type { MoviePoster } from "./movie-pack";

export function MovieArt({ movie }: { movie: MoviePoster }) {
    const [failed, setFailed] = useState(false);
    if (failed) return <span role="status">海报暂时无法显示</span>;
    return <img src={`/film-cards/movies/${encodeURIComponent(movie.id)}.webp`} alt="" loading="lazy" decoding="async" draggable={false} onError={() => setFailed(true)} />;
}
