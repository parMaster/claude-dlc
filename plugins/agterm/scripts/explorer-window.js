// Show a local page in a window of its own, for a terminal that has no overlays.
//
// Usage: osascript -l JavaScript explorer-window.js <page.html> <colors as json> <window background, #rrggbb>
//
// Prints "ready" once the window is up. The process ends when the window closes.
ObjC.import('Cocoa');
ObjC.import('WebKit');

function run([page, colors, background]) {
  const app = $.NSApplication.sharedApplication;
  app.setActivationPolicy($.NSApplicationActivationPolicyRegular);

  const screen = $.NSScreen.mainScreen.visibleFrame;
  const width = screen.size.width * 0.9;
  const height = screen.size.height * 0.92;
  const frame = $.NSMakeRect(screen.origin.x + (screen.size.width - width) / 2, screen.origin.y + (screen.size.height - height) / 2, width, height);
  const style = $.NSWindowStyleMaskTitled | $.NSWindowStyleMaskClosable | $.NSWindowStyleMaskResizable | $.NSWindowStyleMaskFullSizeContentView;
  const win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(frame, style, $.NSBackingStoreBuffered, false);
  win.title = 'Code Explorer';
  // the page has its own top bar with a close button
  win.titlebarAppearsTransparent = true;
  win.titleVisibility = $.NSWindowTitleHidden;
  for (const button of [0, 1, 2]) win.standardWindowButton(button).hidden = true;
  win.releasedWhenClosed = false;
  const rgb = parseInt(background.slice(1), 16);
  win.backgroundColor = $.NSColor.colorWithSRGBRedGreenBlueAlpha((rgb >> 16) / 255, ((rgb >> 8) & 255) / 255, (rgb & 255) / 255, 1);

  ObjC.registerSubclass({
    name: 'ExplorerDelegate',
    protocols: ['NSWindowDelegate', 'WKUIDelegate'],
    methods: {
      'windowWillClose:': {types: ['void', ['id']], implementation: () => app.terminate(null)},
      // a web link goes to the browser; it must never replace the page
      'webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:': {
        types: ['id', ['id', 'id', 'id', 'id']],
        implementation: (view, conf, action) => {
          const url = action.request.URL;
          if (/^https?$/i.test(ObjC.unwrap(url.scheme) || '')) $.NSWorkspace.sharedWorkspace.openURL(url);
          return $();
        },
      },
    },
  });
  const delegate = $.ExplorerDelegate.alloc.init;
  win.delegate = delegate;

  // the page takes its theme from the variables that agterm sets in its own overlays
  const setup = `for (const [name, value] of Object.entries(${colors})) document.documentElement.style.setProperty('--agterm-' + name, value);
    addEventListener('click', (ev) => {
      const link = ev.target.closest && ev.target.closest('a[href]');
      if (!link || link.protocol === 'file:') return;
      ev.preventDefault();
      window.open(link.href);
    }, true);`;
  const conf = $.WKWebViewConfiguration.alloc.init;
  conf.userContentController.addUserScript(
    $.WKUserScript.alloc.initWithSourceInjectionTimeForMainFrameOnly(setup, $.WKUserScriptInjectionTimeAtDocumentStart, true));
  const web = $.WKWebView.alloc.initWithFrameConfiguration(win.contentView.bounds, conf);
  web.autoresizingMask = $.NSViewWidthSizable | $.NSViewHeightSizable;
  web.UIDelegate = delegate;
  // the window's color shows until the first paint, instead of white
  web.setValueForKey(false, 'drawsBackground');
  win.contentView.addSubview(web);

  // Cmd-W, and copy and paste in a note, exist only as menu items
  const bar = $.NSMenu.alloc.init;
  const menu = (title, items) => {
    const top = $.NSMenuItem.alloc.init;
    const sub = $.NSMenu.alloc.initWithTitle(title);
    for (const [name, action, key] of items) sub.addItemWithTitleActionKeyEquivalent(name, action, key);
    top.submenu = sub;
    bar.addItem(top);
  };
  menu('Code Explorer', [['Close', 'close', 'w'], ['Quit', 'terminate:', 'q']]);
  menu('Edit', [['Undo', 'undo:', 'z'], ['Redo', 'redo:', 'Z'], ['Cut', 'cut:', 'x'], ['Copy', 'copy:', 'c'], ['Paste', 'paste:', 'v'],
    ['Select All', 'selectAll:', 'a']]);
  app.mainMenu = bar;

  const url = $.NSURL.fileURLWithPath(page);
  web.loadFileURLAllowingReadAccessToURL(url, url);
  win.makeKeyAndOrderFront(null);
  win.makeFirstResponder(web);
  app.activateIgnoringOtherApps(true);
  $.NSFileHandle.fileHandleWithStandardOutput.writeData($('ready\n').dataUsingEncoding($.NSUTF8StringEncoding));
  app.run;
}
