import { Avatar as GeneratedAvatar, Style } from "@dicebear/core/lite";
import shapes from "@dicebear/styles/shapes.json";
import { UserRound } from "lucide-react";
import { useMemo } from "react";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";

// Shapes artwork is CC0; render locally so author names never leave the browser.
const authorStyle = new Style(shapes);

export function authorAvatarDataUri(author: string): string {
    return new GeneratedAvatar(authorStyle, {
        seed: author.trim().replace(/^@/, "").normalize("NFC").toLocaleLowerCase("en-US"),
        size: 64,
        animation: false,
        idRandomization: false,
    }).toDataUri();
}

export function InspirationAuthorAvatar({ author }: { author: string }) {
    const src = useMemo(() => authorAvatarDataUri(author), [author]);
    return (
        <Avatar aria-hidden="true" className="v0-home-author-avatar size-9 shrink-0 overflow-hidden ring-1 ring-white/10">
            <AvatarImage src={src} alt="" />
            <AvatarFallback className="bg-zinc-900 text-zinc-400">
                <UserRound className="size-4" />
            </AvatarFallback>
        </Avatar>
    );
}
