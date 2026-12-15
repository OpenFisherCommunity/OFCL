# Keep the filename portable across Windows PowerShell 5.1 code pages.
'RF4 ' + (-join [char[]](0x5F00, 0x6E90, 0x7248, 0x542F, 0x52A8, 0x5668)) + '.exe'
