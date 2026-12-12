package server

import (
	"regexp"
	"strings"
)

var (
	mdComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	mdImage   = regexp.MustCompile(`!\[([^\]]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	mdImgTag  = regexp.MustCompile(`(?i)<img\b[^>]*\bsrc\s*=\s*["']([^"']+)["'][^>]*>`)
	mdImgAlt  = regexp.MustCompile(`(?i)\balt\s*=\s*["']([^"']*)["']`)
	mdVideo   = regexp.MustCompile(`(?m)^[ \t]*(https://github\.com/user-attachments/assets/\S+)[ \t]*$`)
	mdSummary = regexp.MustCompile(`(?is)<summary>(.*?)</summary>`)
	mdTags    = regexp.MustCompile(`(?i)</?(details|summary|p|div|br|sub|sup)\b[^>]*>`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)
	mdTask    = regexp.MustCompile(`(?m)^(\s*[-*])\s+\[([ xX])\]\s`)
	mdBlank   = regexp.MustCompile(`\n{3,}`)
)

// translate turns a GitHub description into what a card shows: Discord's
// smaller markdown, with the files it shows, images and videos, taken out
// to be attached instead, in order.
func translate(body string) (text string, files []string) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = mdComment.ReplaceAllString(body, "")
	take := func(re *regexp.Regexp) {
		body = re.ReplaceAllStringFunc(body, func(m string) string {
			sub := re.FindStringSubmatch(m)
			files = append(files, sub[len(sub)-1])
			return ""
		})
	}
	take(mdImage)
	take(mdImgTag)
	take(mdVideo)
	body = mdSummary.ReplaceAllString(body, "**$1**")
	body = mdTags.ReplaceAllString(body, "")
	body = mdHeading.ReplaceAllString(body, "**$1**")
	body = mdTask.ReplaceAllStringFunc(body, func(m string) string {
		sub := mdTask.FindStringSubmatch(m)
		if sub[2] == " " {
			return sub[1] + " ☐ "
		}
		return sub[1] + " ☑ "
	})
	body = tables(body)
	body = mdBlank.ReplaceAllString(strings.TrimSpace(body), "\n\n")
	return body, files
}

// tables puts GitHub's tables, which Discord does not draw, in code
// blocks, where they line up. Lines in code blocks are left alone.
func tables(body string) string {
	var out []string
	code, table := false, false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			code = !code
		}
		row := !code && strings.HasPrefix(strings.TrimSpace(l), "|")
		if row != table {
			out = append(out, "```")
		}
		table = row
		out = append(out, l)
	}
	if table {
		out = append(out, "```")
	}
	return strings.Join(out, "\n")
}

// captions are the alt texts of a description's images, by URL: what each
// image shows, such as "Before: …", to show above it.
func captions(body string) map[string]string {
	out := map[string]string{}
	for _, m := range mdImage.FindAllStringSubmatch(body, -1) {
		if alt := strings.TrimSpace(m[1]); alt != "" {
			out[m[2]] = alt
		}
	}
	for _, m := range mdImgTag.FindAllStringSubmatch(body, -1) {
		if a := mdImgAlt.FindStringSubmatch(m[0]); a != nil && strings.TrimSpace(a[1]) != "" {
			out[m[1]] = strings.TrimSpace(a[1])
		}
	}
	return out
}

// mdSection is a description's level-two heading, which starts a section.
var mdSection = regexp.MustCompile(`(?m)^##[ \t]+\S.*$`)

// short is what a card and the digest show of a description: its first
// section, which is what changes for someone using it, and its evidence:
// its videos, or its first image when it has none. The rest is on GitHub.
func short(body string) (text string, files []string) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	first := body
	if at := mdSection.FindAllStringIndex(body, 2); len(at) > 0 {
		end := len(body)
		if len(at) > 1 {
			end = at[1][0]
		}
		first = body[at[0][1]:end]
	}
	text, _ = translate(first)
	// Told apart by how they are written, not by their address: GitHub
	// hosts images and videos at the same kind of address.
	body = mdComment.ReplaceAllString(body, "")
	var videos []string
	for _, m := range mdVideo.FindAllStringSubmatch(body, -1) {
		videos = append(videos, m[1])
	}
	if len(videos) > 0 {
		return text, videos
	}
	if m := mdImage.FindStringSubmatch(body); m != nil {
		return text, []string{m[2]}
	}
	if m := mdImgTag.FindStringSubmatch(body); m != nil {
		return text, []string{m[1]}
	}
	return text, nil
}
