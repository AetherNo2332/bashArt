export function studioThemeAssets(id?: string, mode: "light" | "dark" = "light") {
    if (id !== "longying-ink" && id !== "yunhe-xianguan") return undefined;
    const directory = `/themes/${id}`;
    const hero = id === "longying-ink" ? "hero.webp" : mode === "dark" ? "hero-night.webp" : "hero-day.webp";
    return { directory, hero: `${directory}/${hero}` };
}
