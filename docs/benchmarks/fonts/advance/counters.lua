local n = -120

function _update()
  n += 5
  if n > 120 then n = -120 end
end

function counters()
  print(flr(mid(-99, n, 99)), 10, 24, 7)
  print(flr(mid(0, n, 99)), 10, 36, 11)
  print(n / 8, 10, 48, 7)
end

function _draw()
  cls(0)
  counters()
  print("AΩg", -4, -2, 11)
  print("AΩgA", 229, 72, 7)
  print("AA", 237, 114, 11)
  print("AΩ", 8, 154, 7)
end
