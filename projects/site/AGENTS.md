# RULES

- the website is for someone deciding whether to use a product, then
  installing and using it: say what each product does for them, not how it
  is built
- this folder is the front page only. Each product's pages are in its own
  `site/` folder, and change with that product

# LAYOUT

- `index.md` is the front page: the site's name as its heading, and a line
  about the projects. The framework adds a card for each product, with the
  first paragraph of its `site/index.md`
- the framework's README, under `harness site`, says what a page's Markdown
  can use, such as its latest release and screenshots from its gallery

# TESTS

- `harness tool test` builds the site and fails on what is wrong with a page
