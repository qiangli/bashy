# The person's own browser (live mode)

Deep companion to `skills/bashy/SKILL.md`, moved there so the main page stays short. Read it when a task involves the person's signed-in browser.

## The person's own browser (live mode)

With the bashy live extension, `bashy browser --mode live …` works in the
person's own signed-in browser. One hub reaches every browser and every
browser profile that has the extension:

    bashy browser hub status                                      # the connected profiles, and the flags for each
    bashy browser --mode live --browser edge tabs                 # Edge, first profile
    bashy browser --mode live --browser chrome --profile 2 tabs   # Chrome, second profile

Name `--browser` (brave, chrome, edge) and `--profile N` whenever more than one
profile is connected; a call that names none still runs and says on stderr
which profile it reached. Ask the person which profile they mean when it is
not clear. Submit, sign-in, consent and payment stay the person's click.
Install and form-filling steps: `bashy kb show bashy-live-browser-extension`.
