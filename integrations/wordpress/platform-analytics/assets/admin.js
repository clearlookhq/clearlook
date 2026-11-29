// Connect opens in a popup so the settings tab stays put; a blocked popup falls back to this tab.
document.addEventListener('DOMContentLoaded', function () {
  var form = document.getElementById('pa-connect')
  if (!form) return
  form.addEventListener('submit', function () {
    var w = 520, h = 720
    var left = Math.max(0, (screen.width - w) / 2), top = Math.max(0, (screen.height - h) / 2)
    var pop = window.open('about:blank', 'pa-connect', 'popup=yes,width=' + w + ',height=' + h + ',left=' + left + ',top=' + top)
    if (pop) form.target = 'pa-connect'
  })
})
