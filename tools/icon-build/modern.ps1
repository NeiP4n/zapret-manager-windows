# Generate the multiresolution Windows icon without a background matte.
Add-Type -AssemblyName System.Drawing
$ErrorActionPreference='Stop'
$root=Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
$entries=@()
foreach($size in @(16,20,24,28,32,36,40,44,48,56,64,72,80,96,128,256)){
 $bmp=[Drawing.Bitmap]::new($size,$size,[Drawing.Imaging.PixelFormat]::Format32bppArgb)
 $g=[Drawing.Graphics]::FromImage($bmp)
 $g.SmoothingMode=[Drawing.Drawing2D.SmoothingMode]::AntiAlias
 $g.Clear([Drawing.Color]::Transparent)
 $g.ScaleTransform($size/32.0,$size/32.0)
 $path=[Drawing.Drawing2D.GraphicsPath]::new()
 $path.AddArc(2,2,8,8,180,90);$path.AddArc(22,2,8,8,270,90);$path.AddArc(22,22,8,8,0,90);$path.AddArc(2,22,8,8,90,90);$path.CloseFigure()
 $brush=[Drawing.Drawing2D.LinearGradientBrush]::new([Drawing.RectangleF]::new(2,2,28,28),[Drawing.Color]::FromArgb(255,66,54,49),[Drawing.Color]::FromArgb(255,36,32,30),45)
 $g.FillPath($brush,$path)
 $pen=[Drawing.Pen]::new([Drawing.Color]::FromArgb(255,239,163,131),3.1)
 $pen.StartCap=[Drawing.Drawing2D.LineCap]::Round;$pen.EndCap=[Drawing.Drawing2D.LineCap]::Round;$pen.LineJoin=[Drawing.Drawing2D.LineJoin]::Round
 $g.DrawLines($pen,[Drawing.PointF[]]@([Drawing.PointF]::new(10,10),[Drawing.PointF]::new(22,10),[Drawing.PointF]::new(10,22),[Drawing.PointF]::new(22,22)))
 $g.Dispose()
 $clear=[Drawing.Color]::FromArgb(0,0,0,0)
 for($i=0;$i -lt $size;$i++){$bmp.SetPixel($i,0,$clear);$bmp.SetPixel($i,($size-1),$clear);$bmp.SetPixel(0,$i,$clear);$bmp.SetPixel(($size-1),$i,$clear)}
 if($size -le 48){
  $stream=[IO.MemoryStream]::new();$w=[IO.BinaryWriter]::new($stream)
  $stride=[int]([Math]::Ceiling($size/32.0)*4);$mask=[byte[]]::new($stride*$size)
  $w.Write([uint32]40);$w.Write([int32]$size);$w.Write([int32]($size*2));$w.Write([uint16]1);$w.Write([uint16]32)
  $w.Write([uint32]0);$w.Write([uint32]($size*$size*4+$stride*$size))
  1..4 | ForEach-Object {$w.Write([uint32]0)}
  for($y=$size-1;$y -ge 0;$y--){for($x=0;$x -lt $size;$x++){
   $c=$bmp.GetPixel($x,$y);if($c.A -eq 0){$w.Write([uint32]0);$mask[($size-1-$y)*$stride+[int]([Math]::Floor($x/8.0))] = $mask[($size-1-$y)*$stride+[int]([Math]::Floor($x/8.0))] -bor (0x80 -shr ($x%8))}
   else{$w.Write([byte]$c.B);$w.Write([byte]$c.G);$w.Write([byte]$c.R);$w.Write([byte]$c.A)}
  }}
  $w.Write($mask);$w.Flush();$payload=$stream.ToArray();$w.Dispose();$stream.Dispose()
 }else{
  $stream=[IO.MemoryStream]::new();$bmp.Save($stream,[Drawing.Imaging.ImageFormat]::Png);$payload=$stream.ToArray();$stream.Dispose()
 }
 $entries+=,@($size,$payload)
 $pen.Dispose();$brush.Dispose();$path.Dispose();$bmp.Dispose()
}
$stream=[IO.MemoryStream]::new();$w=[IO.BinaryWriter]::new($stream)
$w.Write([uint16]0);$w.Write([uint16]1);$w.Write([uint16]$entries.Count);$offset=6+16*$entries.Count
foreach($e in $entries){$size=$e[0];$dim=$size%256;$w.Write([byte]$dim);$w.Write([byte]$dim);$w.Write([byte]0);$w.Write([byte]0);$w.Write([uint16]1);$w.Write([uint16]32);$w.Write([uint32]$e[1].Length);$w.Write([uint32]$offset);$offset+=$e[1].Length}
foreach($e in $entries){$w.Write([byte[]]$e[1])};$w.Flush();$bytes=$stream.ToArray();$w.Dispose();$stream.Dispose()
foreach($rel in @('cmd/zapret-manager/app.ico','cmd/zapret-manager/tray.ico')){[IO.File]::WriteAllBytes((Join-Path $root $rel),$bytes)}
