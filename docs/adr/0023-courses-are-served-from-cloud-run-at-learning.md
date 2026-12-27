# Serve the Owner's courses from Cloud Run at `learning.<domain>`

The Owner's courses (`feriosch/nando-learning`: static HTML lessons, one folder per topic) are served by a third Cloud Run service, `nando-learning`, in `asia-northeast1` on `learning.<domain>`. It is an nginx image of the repo as it is, deployed on every merge to `main` the way `nando-web` is (ADR 0001). We chose this so the Owner can study from any browser, mostly a laptop, without cloning the repo, at no cost: the site is about 400 KB and scales to zero.

## Considered Options

- **Inside nando-web's image, under `/learning`**: rejected. It would tie two unrelated repos into one build, and the app's service worker could keep serving old lessons.
- **A Cloud Storage bucket behind a load balancer**: rejected. The load balancer costs about $18 a month, and it is a new kind of hosting to keep up.
- **GitHub Pages**: rejected. It is outside Nando's GCP project, and it would need a paid plan if the repo turned private.
- **Only for the Owner** (behind a Nando Session or Google's Identity-Aware Proxy): rejected for now. The courses hold no personal data and the repo is public. A Session check would need nginx to ask nando-server on every request; IAP needs the load balancer.

## Consequences

- The site is public, like the repo, and kept out of search engines (`robots.txt` and an `X-Robots-Tag: noindex` header). Only dotfiles are left out of the image.
- The Nando app does not link to it. The lesson pages do call `api.<domain>`, to keep the Completed Lessons (ADR 0024).
- Everything is served `no-cache`: lesson files have no hashed names, so the browser revalidates and a fix shows at once.
- The deploy signs in through Workload Identity Federation as nando-web's deploy service account, with the same repo variables. The service runs as its own runtime service account, `nando-learning@`, with no roles. The Owner set this up once by the checklist in #333.
- If Nando ever needs a course to be private, the options above are where to start.
