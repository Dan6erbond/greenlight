import DOMPurify from "dompurify";
import parse, { type DOMNode, domToReact, Element } from "html-react-parser";
import { useMemo } from "react";
import { BrowserLink } from "./pr-row";

// What a comment may consist of. Everything else is dropped, with its text
// kept; styles, classes, ids and data attributes too.
const allowed = {
  ALLOWED_TAGS: [
    "a", "b", "blockquote", "br", "code", "dd", "del", "details", "div", "dl", "dt", "em", "h1", "h2", "h3", "h4", "h5", "h6",
    "hr", "i", "img", "ins", "kbd", "li", "ol", "p", "pre", "s", "span", "strong", "sub", "summary", "sup", "table", "tbody",
    "td", "th", "thead", "tr", "ul",
  ],
  ALLOWED_ATTR: ["href", "src", "alt", "start"],
  ALLOW_DATA_ATTR: false,
  ALLOW_ARIA_ATTR: false,
};

/**
 * A comment as the forge rendered it, made safe: the HTML is sanitized, links
 * open in the browser, and images are links to them, so showing a comment
 * loads nothing. `baseUrl` is what relative links are resolved against.
 */
export function CommentBody({ html, baseUrl }: { html: string; baseUrl: string }) {
  const content = useMemo(() => {
    const replace = (node: DOMNode) => {
      if (!(node instanceof Element)) return undefined;
      if (node.name === "img") {
        const text = node.attribs.alt ? `Image: ${node.attribs.alt}` : "Image";
        // Inside a link, the link itself opens the image.
        return hasLinkAbove(node) ? <>{text}</> : <Link href={node.attribs.src} baseUrl={baseUrl}>{text}</Link>;
      }
      if (node.name === "a") {
        return (
          <Link href={node.attribs.href} baseUrl={baseUrl}>
            {domToReact(node.children as DOMNode[], { replace })}
          </Link>
        );
      }
      return undefined;
    };
    return parse(DOMPurify.sanitize(html, allowed), { replace });
  }, [html, baseUrl]);

  return (
    <div className="flex min-w-0 flex-col gap-2 [overflow-wrap:anywhere] select-text [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_blockquote]:text-muted-foreground [&_code]:rounded-sm [&_code]:bg-muted [&_code]:px-1 [&_code]:font-mono [&_code]:text-xs [&_h1]:font-medium [&_h2]:font-medium [&_h3]:font-medium [&_h4]:font-medium [&_ol]:list-decimal [&_ol]:pl-5 [&_pre]:max-w-full [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-muted [&_pre]:p-2 [&_pre]:font-mono [&_pre]:text-xs [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_summary]:cursor-pointer [&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_td]:border [&_td]:px-2 [&_td]:py-1 [&_th]:border [&_th]:px-2 [&_th]:py-1 [&_th]:text-left [&_ul]:list-disc [&_ul]:pl-5">
      {content}
    </div>
  );
}

function hasLinkAbove(node: Element): boolean {
  for (let p = node.parent; p; p = p.parent) if (p instanceof Element && p.name === "a") return true;
  return false;
}

function Link({ href, baseUrl, children }: { href?: string; baseUrl: string; children: React.ReactNode }) {
  const url = href ? URL.parse(href, baseUrl) : null;
  if (!url || !["http:", "https:"].includes(url.protocol)) return <>{children}</>;
  return (
    <BrowserLink url={url.href} className="inline min-h-0 text-info underline">
      {children}
    </BrowserLink>
  );
}
