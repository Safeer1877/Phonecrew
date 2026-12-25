"""Writes the .DS_Store file that tells Finder how to show the disk image:
Phonecrew on the left, the Applications folder on the right, help below."""
import sys

from ds_store import DSStore

with DSStore.open(sys.argv[1], "w+") as d:
    d["."]["bwsp"] = {
        "ShowSidebar": False, "ShowStatusBar": False, "ShowTabView": False, "ShowToolbar": False,
        "ShowPathbar": False, "ContainerShowSidebar": False, "WindowBounds": "{{300, 200}, {560, 420}}",
    }
    d["."]["icvp"] = {
        "viewOptionsVersion": 1, "arrangeBy": "none", "iconSize": 112.0, "textSize": 13.0, "gridSpacing": 100.0,
        "gridOffsetX": 0.0, "gridOffsetY": 0.0, "labelOnBottom": True, "showIconPreview": True, "showItemInfo": False,
        "backgroundType": 1, "backgroundColorRed": 0.902, "backgroundColorGreen": 0.922, "backgroundColorBlue": 0.937,
    }
    d["."]["vSrn"] = ("long", 1)
    d["Phonecrew.app"]["Iloc"] = (150, 130)
    d["Applications"]["Iloc"] = (410, 130)
    d["If the Mac blocks it.txt"]["Iloc"] = (280, 300)
