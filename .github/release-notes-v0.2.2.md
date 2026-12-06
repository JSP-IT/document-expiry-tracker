With single sign-on on and password sign-in off (`AUTH_LOCAL_LOGIN=false`, as in JSP Business Suite), the sign-in page now goes straight to single sign-on. A person who is already signed in to the suite opens the tracker, for example from a bookmark, without clicking the sign-in button.

After signing out the page stays and says "You have signed out.", with the button to sign in again. The page also stays when it shows a sign-in error. With password sign-in on, or without single sign-on, nothing changes.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.2.2` (or `:0.2`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
