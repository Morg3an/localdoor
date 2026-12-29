# Paper test for `localdoor guide`

The guide doesn't exist yet. This test finds out whether its wording works before any code is written. All apps and results here are made up.

## How to run it (about 10 minutes per person)
- Ask three people, ideally a developer, someone who runs apps made by others, and someone who knows security.
- Show one screen at a time, starting with "Today's report". Don't show them the "Good answers" part.
- For each screen, ask: **"What is wrong here, if anything?"** and **"What would you do?"** For A to D, then show the details and ask: **"Does this help you, or not?"**
- On the start screen, only ask which one they would pick, and why.
- Don't explain or correct anything until the end. Write down their words, above all the ones they stumble over.

## Today's report
```
PORT   PROCESS      ADDRESS    VERDICT
4000   notes-app    127.0.0.1  Only the browser's prompt protects this
       exposure     pass: loopback only
       host         gap: answered a request for another site's name
       fix          reject unknown Host headers
       http-origin  pass: other sites can't read replies
       ws-origin    none-found: no WebSocket found on 5 common paths
       ws-rebind    none-found: no WebSocket found on 5 common paths
```

## Start screen
```
EXAMPLE

localdoor looked at 4 apps on this computer. Let's go through them.
What describes you best? This only changes what you see first.

  1  I write the code
  2  I only run the apps
  3  I know security

1, 2 or 3 to choose   Enter to skip   q quit
```

## Screen A
```
EXAMPLE   App 1 of 4                                   photo-app, port 8000

Other devices on your network may be able to open this app.

How that could happen
  You use your laptop on the Wi-Fi in a cafe.
  Someone on the same Wi-Fi tries port 8000 on your laptop.
  If no firewall blocks them, photo-app could answer.

What to do
  If you wrote it:     make it listen on 127.0.0.1, which means "this
                       computer only"
  If you only run it:  look for a setting called "host", "bind" or
                       "listen address", and set it to 127.0.0.1
  If you want to open it from other devices, leave this as it is, and
  make sure the app asks for a login.

d details   n next   q quit
```
Details:
```
What we saw   it listens on 0.0.0.0, which means every network this
              computer is on
What we sent  nothing, this check only looks at the address
Not tested    whether a firewall blocks it
```

## Screen B
```
EXAMPLE   App 2 of 4                                     my-shop, port 3000

Other websites could read what this app shows.
Only your browser's permission prompt stands in the way.

How that could happen
  You visit a bad website. You allow the prompt, or the site gets past it.
  The site asks your browser to fetch a page from port 3000.
  my-shop answers, and tells the browser that any website may read it.

What to do
  If you wrote it:     allow only websites you know in
                       Access-Control-Allow-Origin
  If you only run it:  look for a setting called "allowed origins" or
                       "CORS". If there is none, ask the makers

d details   n next   b back   q quit
```
Details:
```
What we sent  GET / with Origin: https://localdoor-probe.invalid
What we got   200, with Access-Control-Allow-Origin: *
Meaning       any website can read replies that need no login
Not tested    other pages
```

## Screen C
```
EXAMPLE   App 3 of 4                                   notes-app, port 4000

A website could trick your browser into treating this app as its own.
Only your browser's permission prompt stands in the way.

How that could happen
  You visit a bad website. You allow the prompt, or the site gets past it.
  The site points its own name at your computer ("DNS rebinding").
  Your browser now takes notes-app for part of that site, so the site
  could read what notes-app answers.

What to do
  If you wrote it:     refuse requests whose Host header has a name you
                       don't know
  If you only run it:  look for a setting called "allowed hosts" or
                       "trusted hosts". If there is none, ask the makers

d details   n next   b back   q quit
```
Details:
```
What we sent  GET / with Host: localdoor-probe.invalid:4000
What we got   200, the same as when we used its real address
Can be wrong  if the app gives everyone the same error page
Not tested    other pages
```

## Screen D
```
EXAMPLE   App 4 of 4                                   music-app, port 5000

We found no gap here. That doesn't prove the app is safe.

What we tested
  It listens on this computer only.
  Its start page refused a request that used another website's name.
  Other websites can't read its start page.
  We found no WebSocket (a live connection) in 5 common places.

What we didn't test
  Its other pages, its login, and bugs in the app itself.
  Whether it acts on requests that other websites send.

What to do
  Nothing because of this result.

d details   b back   q quit
```
Details:
```
What we sent  GET / with Host: localdoor-probe.invalid:5000
What we got   403, but 200 when we used its real address
What we sent  GET / and OPTIONS / with
              Origin: https://localdoor-probe.invalid
What we got   no Access-Control-Allow-Origin
```

---

## Good answers (don't show these)
Their own words are fine. Both parts must be right.

| Screen | What is wrong | What to do | Wrong if they say |
|---|---|---|---|
| Today's report and C | a website could get to the app through my browser | limit the names it accepts, or look for that setting | "I've been hacked" |
| A | others on my network may get in | let only this computer reach it, or keep it open on purpose with a login | "anyone on the internet can get in" |
| B | a website could read what the app shows | limit which websites may read it, or look for that setting | "websites are reading it right now" |
| D | nothing was found, but not everything was tested | nothing | "this app is safe" |

## Results
Write right, half or wrong. No names, only the kind of person.

| | Developer | Runs apps | Knows security |
|---|---|---|---|
| Today's report | | | |
| A | | | |
| B | | | |
| C | | | |
| D | | | |
| Picked on the start screen | | | |
| Words they stumbled over | | | |

## What the results decide
- **A screen works** if at least 2 of 3 people get it right. Otherwise reword it and test again, with new people if you can.
- **Look closely at the person who only runs apps.** If they get a screen wrong, reword it even if the other two got it right: they need the guide most.
- **If people understand today's report as well as screen C,** the new wording may not be worth it.
- **If the screens work,** the plain wording goes into the report first. Then we decide again whether the guide itself is worth building.
- Three people can show that a text confuses. They can't prove that it's clear to everyone.
