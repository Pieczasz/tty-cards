import rss from "@astrojs/rss";
import type { APIContext } from "astro";
import { publishedPosts } from "../posts";

export async function GET(context: APIContext) {
  const posts = await publishedPosts();

  return rss({
    title: "tty.cards - engineering notes",
    description:
      "Notes from building an SSH server for multiplayer card games in Go.",
    site: context.site ?? "https://www.tty.cards",
    items: posts.map((p) => ({
      title: p.data.title,
      description: p.data.description,
      pubDate: p.data.date,
      link: `/blog/${p.id}/`,
    })),
    customData: "<language>en</language>",
  });
}
