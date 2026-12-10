import { ref } from "vue";

// The app's pages, by the address after # in the window: #/ is Home,
// #/messaging/<channel>/<thread>, #/issues/<n>, and #/repository/… Links
// the built-in platform makes, in issues and messages, are these too.

export type Page = "home" | "messaging" | "issues" | "repository";
export interface Route {
  page: Page;
  /** What follows the page, such as ["pulls", "3"]. */
  parts: string[];
}

export function parse(hash: string): Route {
  const parts = hash
    .replace(/^#\/?/, "")
    .split("/")
    .filter((p) => p !== "")
    .map((p) => decodeURIComponent(p));
  const page = parts.shift() as Page | undefined;
  if (page === "messaging" || page === "issues" || page === "repository") {
    return { page, parts };
  }
  return { page: "home", parts: [] };
}

export const route = ref<Route>(parse(location.hash));
window.addEventListener("hashchange", () => (route.value = parse(location.hash)));

/** The address of a page, such as href("issues", 3). */
export function href(page: Page, ...parts: (string | number)[]): string {
  if (page === "home") return "#/";
  return "#/" + [page, ...parts.map((p) => String(p).split("/").map(encodeURIComponent).join("/"))].join("/");
}

/** Goes to a page. */
export function go(page: Page, ...parts: (string | number)[]) {
  location.hash = href(page, ...parts);
}

/**
 * Follows a link to one of the app's pages in the window, before the
 * desktop framework sends every link to your browser. Call it before
 * openLinksInBrowser.
 */
export function followPageLinks() {
  document.addEventListener(
    "click",
    (e) => {
      const a = e.target instanceof Element ? e.target.closest("a[href]") : null;
      const h = a?.getAttribute("href") ?? "";
      if (h.startsWith("#/")) {
        e.preventDefault();
        location.hash = h;
      }
    },
    true,
  );
}
