/*
 * The service worker: the part of the tracker that runs when the tab is
 * closed. It does one thing — draw the notification a push carries, and open
 * the tracker when it is tapped. No caching, no offline: a beauty routine
 * needs the shelf's prices, and stale prices are worse than no page.
 */
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

self.addEventListener("push", (event) => {
  let data = { title: "Hayat Beauty", body: "", url: "/app/diary", tag: "hb" };
  try {
    data = { ...data, ...event.data.json() };
  } catch {
    // A push without a body still shows the title.
  }
  event.waitUntil(
    self.registration.showNotification(data.title, {
      body: data.body,
      tag: data.tag,
      icon: "/brand/hb-android-chrome-192x192.png",
      badge: "/brand/hb-favicon.png",
      data: { url: data.url },
      renotify: true,
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const url = (event.notification.data && event.notification.data.url) || "/app/diary";
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((list) => {
      for (const client of list) {
        if ("focus" in client) {
          if ("navigate" in client) client.navigate(url);
          return client.focus();
        }
      }
      return self.clients.openWindow(url);
    }),
  );
});
