resource "miniflux_category" "blogs" {
  title = "Blogs"
}

resource "miniflux_feed" "example" {
  feed_url    = "https://blog.example.com/feed.xml"
  category_id = miniflux_category.blogs.id

  title         = "Example blog"
  crawler       = true
  scraper_rules = "article.post"

  block_filter_entry_rules = [
    "EntryTitle=(?i)sponsored",
    "EntryURL=/jobs/",
  ]
}

# Many plain feeds are easier to keep as a map.
resource "miniflux_feed" "plain" {
  for_each = {
    kubernetes = "https://kubernetes.example.com/feed.xml"
    postgres   = "https://postgres.example.com/rss"
  }

  feed_url    = each.value
  category_id = miniflux_category.blogs.id
}
