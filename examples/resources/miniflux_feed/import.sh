# By feed URL, exactly as Miniflux stores it
terraform import miniflux_feed.example "https://blog.example.com/feed.xml"

# By ID
terraform import miniflux_feed.example 42
