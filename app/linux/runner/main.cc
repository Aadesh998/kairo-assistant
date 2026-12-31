#include <glib.h>

#include "my_application.h"

int main(int argc, char** argv) {
  // shortcut: Flutter 3.50 on Intel Iris Xe can freeze when a Wayland window is
  // resized at start, so draw in software; drop this once a newer Flutter works.
  g_setenv("LIBGL_ALWAYS_SOFTWARE", "1", FALSE);

  g_autoptr(MyApplication) app = my_application_new();
  return g_application_run(G_APPLICATION(app), argc, argv);
}
