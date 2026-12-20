resource "miniflux_category" "blogs" {
  title = "Blogs"
}

# Every new user already has the category "All". Importing it by title works on
# any instance, including one rebuilt from scratch.
import {
  to = miniflux_category.all
  id = "All"
}

resource "miniflux_category" "all" {
  title = "All"
}
