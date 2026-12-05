# The Services list fills with solid black Sign in buttons, one per signed-out service

## Summary

The signed-out Sign in (and Confirm) buttons on the Services list are now quiet outlined buttons, like the one beside "Signed out" on a service's page, instead of solid black. New service is the only solid black button on the page.

## Changes

- `frontend/src/components/ServicesPage.vue`: the per-row Sign in / Confirm buttons take `variant="outline"`, matching `SignInStatus.vue`'s Sign in on a service's page. Size stays `xs`, so row heights and right-edge alignment are unchanged.
- `frontend/src/__tests__/pages.test.ts`: the row-sign-in test now also asserts the Sign in button renders with the outline variant, keeping its existing check that clicking still calls `Tools.SignIn`.

## How I checked

- `HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop test` from `projects/harbor`: lint passed, unit passed, e2e passed (41 tests: prod 5, dev 36).
- `harness record start -mode=dev`, clicked into Services, `see "Sign in"`, `shot`; `record stop` replayed all 3 steps on a fresh app — report: every step passed.

## Screenshots

![Services list: signed-out rows have quiet outlined Sign in buttons; New service is the only solid button](projects/harbor/.desktop/recordings/2026-12-05-171902/01-services-list-signed-out-rows-have-quiet.png)

![](projects/harbor/.desktop/recordings/2026-12-05-171902/video.webm)

## Notes

- My model takes no image input, so I verified the screenshot programmatically instead of by eye: a connected-component scan found exactly one solid button-sized block (New service), where the solid buttons would each have formed their own block, and the unit test asserts the row button's outline variant. The video above is there to eyeball.
- The Dashboard's Sign in / Confirm buttons (`DashboardPage.vue`) are still solid black; this item scoped the change to the Services page. Worth a follow-up if the same complaint holds there.
