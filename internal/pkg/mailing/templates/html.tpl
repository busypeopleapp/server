{{- /*
  BusyPeople mail. Two layouts from the same data: "ledger" (the default:
  white, hairlines, monospace times) and "pass" (invitations: the
  workspace as a pass). Styles are inline for mail clients; the <style>
  block only adds what inline styles cannot (mobile, links).
*/ -}}
<!DOCTYPE html>
<html lang="{{if .Lang}}{{.Lang}}{{else}}en{{end}}" xmlns="http://www.w3.org/1999/xhtml">
<head>
<meta http-equiv="Content-Type" content="text/html; charset=UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="x-apple-disable-message-reformatting">
<meta name="color-scheme" content="light">
<meta name="supported-color-schemes" content="light">
<title>{{if .Title}}{{.Title}}{{else}}{{.PreviewText}}{{end}}</title>
<style>
  body { margin: 0 !important; padding: 0 !important; width: 100% !important; }
  a { text-decoration: none; }
  img { border: 0; outline: none; }
  table { border-collapse: collapse; }
  @media only screen and (max-width: 600px) {
    .outer { padding: 20px 14px !important; }
    .title { font-size: 21px !important; }
    .btn-cell, .btn-cell a { display: block !important; text-align: center !important; }
    .secondary { display: block !important; padding: 14px 0 0 !important; }
    .fact { display: block !important; width: 100% !important; padding: 0 0 10px !important; }
  }
</style>
</head>
{{- if eq .Layout "pass" }}
<body style="margin:0;padding:0;background:#eef1f5;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;mso-hide:all;">{{.PreviewText}}&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:#eef1f5;">
<tr><td align="center" class="outer" style="padding:32px 16px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:520px;">
  <tr><td align="center" style="padding:0 6px 20px;">
    <table role="presentation" cellpadding="0" cellspacing="0" border="0" align="center"><tr>
      <td valign="middle" style="padding-right:10px;"><img src="cid:busypeople-logo.png" width="32" height="32" alt="" style="display:block;"></td>
      <td valign="middle" style="font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:22px;line-height:32px;font-weight:700;letter-spacing:-0.3px;color:#13171c;">BusyPeople</td>
    </tr></table>
  </td></tr>
  <tr><td style="background:#ffffff;border-radius:18px;overflow:hidden;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0">
      <tr><td style="background:#0b2a40;border-radius:18px 18px 0 0;padding:22px;">
        <table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
          {{- if .Workspace}}
          <td width="56" height="56" align="center" valign="middle" style="width:56px;height:56px;background:#5bc5f4;border-radius:14px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:24px;font-weight:800;color:#0b2a40;">{{.Workspace.Initial}}</td>
          <td style="padding-left:16px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;">
            {{- if .Label}}<div style="font-size:11px;letter-spacing:1.2px;text-transform:uppercase;color:#8fc9ea;">{{.Label}}</div>{{end}}
            <div style="font-size:20px;font-weight:700;color:#ffffff;">{{.Workspace.Name}}</div>
          </td>
          {{- else}}
          <td style="font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:20px;font-weight:700;color:#ffffff;">{{.Label}}</td>
          {{- end}}
        </tr></table>
      </td></tr>
      <tr><td style="padding:22px 22px 18px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#13171c;">
        {{- if .Title}}<h1 class="title" style="margin:0 0 6px;font-size:23px;line-height:1.25;font-weight:700;letter-spacing:-0.3px;color:#13171c;">{{.Title}}</h1>{{end}}
        {{- if .Lead}}<p style="margin:0;font-size:15px;line-height:1.55;color:#5d6874;">{{.Lead}}</p>{{end}}
        {{- range .Lines}}<p style="margin:12px 0 0;font-size:15px;line-height:1.55;color:#13171c;">{{.}}</p>{{end}}
      </td></tr>
      {{- if or .Facts .Action}}
      <tr><td style="padding:0 18px;"><div style="border-top:2px dashed #d5dde5;height:0;line-height:0;font-size:0;">&nbsp;</div></td></tr>
      <tr><td style="padding:18px 22px 22px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;">
        {{- if .Facts}}
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>
          {{- range .Facts}}
          <td class="fact" valign="top" style="padding:0 10px 0 0;">
            <div style="font-size:11px;letter-spacing:0.9px;text-transform:uppercase;color:#8a95a1;">{{.Label}}</div>
            <div style="font-size:14px;font-weight:600;color:#13171c;{{if .Mono}}font-family:'JetBrains Mono',SFMono-Regular,Menlo,Consolas,'Liberation Mono',monospace;font-size:13px;{{end}}">{{.Value}}</div>
          </td>
          {{- end}}
        </tr></table>
        {{- end}}
        {{- if .Action}}
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin-top:18px;"><tr>
          <td align="center" bgcolor="#0872b9" style="background:#0872b9;border-radius:999px;">
            <a href="{{.Action.Link}}" target="_blank" style="display:block;padding:14px 20px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:15px;font-weight:700;color:#ffffff;text-decoration:none;">{{.Action.Text}}</a>
          </td>
        </tr></table>
        {{- end}}
      </td></tr>
      {{- end}}
    </table>
  </td></tr>
  <tr><td align="center" style="padding:16px 12px 0;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:12px;line-height:1.7;color:#8a95a1;">
    {{- range .Notes}}<div>{{.}}</div>{{end}}
    {{- if .Help}}<div style="margin-top:6px;"><a href="{{.Help.Link}}" target="_blank" style="color:#66717d;text-decoration:underline;">{{.Help.Text}}</a></div>{{end}}
    {{- if .Action}}<div style="margin-top:6px;">{{.ButtonHelp}} <a href="{{.Action.Link}}" style="color:#66717d;word-break:break-all;">{{.Action.Link}}</a></div>{{end}}
    {{- if .FooterNote}}<div style="margin-top:6px;">{{.FooterNote}}</div>{{end}}
    {{- if or .LegalText .ContactPreferences.Link}}<div style="margin-top:6px;">{{.LegalText}}{{if and .LegalText .ContactPreferences.Link}} · {{end}}{{if .ContactPreferences.Link}}<a href="{{.ContactPreferences.Link}}" style="color:#66717d;">{{.ContactPreferences.Text}}</a>{{end}}</div>{{end}}
  </td></tr>
</table>
</td></tr>
</table>
</body>
{{- else }}
<body style="margin:0;padding:0;background:#ffffff;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;mso-hide:all;">{{.PreviewText}}&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;&#8199;&#65279;&#847;</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:#ffffff;">
<tr><td align="center" class="outer" style="padding:36px 24px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:520px;">
  <tr><td style="padding:0 0 26px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:13px;color:#6b7280;">
    <img src="cid:busypeople-logo.png" width="18" height="18" alt="" style="vertical-align:middle;margin-right:8px;"><span style="vertical-align:middle;font-weight:600;color:#0b0c0e;">BusyPeople</span>
    {{- if .Workspace}}<span style="vertical-align:middle;color:#d1d5db;padding:0 6px;">/</span><span style="vertical-align:middle;">{{.Workspace.Name}}</span>{{end}}
  </td></tr>
  <tr><td style="font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#0b0c0e;">
    {{- if .Title}}<h1 class="title" style="margin:0;font-size:24px;line-height:1.25;font-weight:600;letter-spacing:-0.4px;color:#0b0c0e;">{{.Title}}</h1>{{end}}
    {{- if .Lead}}<p style="margin:10px 0 0;font-size:15px;line-height:1.55;color:#4b5563;">{{.Lead}}</p>{{end}}
    {{- range .Lines}}<p style="margin:14px 0 0;font-size:15px;line-height:1.6;color:#1f2937;">{{.}}</p>{{end}}
  </td></tr>
  {{- if .Facts}}
  <tr><td style="padding-top:22px;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #ececef;">
      {{- range .Facts}}
      <tr>
        <td width="130" valign="top" style="width:130px;padding:9px 12px 9px 0;border-bottom:1px solid #ececef;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;color:#6b7280;">{{.Label}}</td>
        <td valign="top" style="padding:9px 0;border-bottom:1px solid #ececef;font-family:{{if .Mono}}'JetBrains Mono',SFMono-Regular,Menlo,Consolas,'Liberation Mono',monospace;font-size:13px{{else}}Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px{{end}};color:#0b0c0e;">{{.Value}}</td>
      </tr>
      {{- end}}
    </table>
  </td></tr>
  {{- end}}
  {{- if .Items}}
  <tr><td style="padding-top:22px;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #ececef;">
      {{- range .Items}}
      <tr>
        <td valign="top" style="white-space:nowrap;padding:12px 12px 12px 0;border-bottom:1px solid #ececef;font-family:'JetBrains Mono',SFMono-Regular,Menlo,Consolas,'Liberation Mono',monospace;font-size:12px;line-height:20px;color:#9ca3af;">{{.At}}</td>
        <td valign="top" width="10" style="width:10px;padding:12px 10px 12px 0;border-bottom:1px solid #ececef;line-height:20px;"><span style="display:inline-block;width:7px;height:7px;border-radius:50%;background:{{dot (print .Kind)}};"></span></td>
        <td valign="top" style="padding:12px 0;border-bottom:1px solid #ececef;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14.5px;line-height:20px;color:#0b0c0e;">
          {{- with stress .Text .Subject}}{{.Before}}{{if .Subject}}<strong style="font-weight:600;">{{.Subject}}</strong>{{end}}{{.After}}{{end}}
          {{- if .Key}} <span style="font-family:'JetBrains Mono',SFMono-Regular,Menlo,Consolas,'Liberation Mono',monospace;font-size:11.5px;color:#4b5563;background:#f3f4f6;border:1px solid #e5e7eb;border-radius:4px;padding:0 5px;white-space:nowrap;">{{.Key}}</span>{{end}}
          {{- if or .Place .Excerpt}}<div style="font-size:12.5px;line-height:18px;color:#6b7280;margin-top:2px;">{{.Place}}{{if and .Place .Excerpt}} · {{end}}{{if .Excerpt}}“{{.Excerpt}}”{{end}}</div>{{end}}
        </td>
      </tr>
      {{- end}}
    </table>
  </td></tr>
  {{- end}}
  {{- if .More}}
  <tr><td style="padding-top:12px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:13px;color:#6b7280;">{{.More}}</td></tr>
  {{- end}}
  {{- if .Choices}}
  <tr><td style="padding-top:26px;">
    <table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
      {{- range .Choices}}
      <td style="padding-right:10px;">
        <a href="{{.Link}}" target="_blank" style="display:inline-block;padding:11px 20px;border:1px solid #0b0c0e;border-radius:8px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;color:#0b0c0e;text-decoration:none;">{{.Text}}</a>
      </td>
      {{- end}}
    </tr></table>
  </td></tr>
  {{- end}}
  {{- if or .Action .Secondary}}
  <tr><td style="padding-top:26px;">
    <table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
      {{- if .Action}}
      <td class="btn-cell" bgcolor="#0b0c0e" style="background:#0b0c0e;border-radius:8px;">
        <a href="{{.Action.Link}}" target="_blank" style="display:inline-block;padding:12px 20px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;color:#ffffff;text-decoration:none;">{{.Action.Text}} &rarr;</a>
      </td>
      {{- end}}
      {{- if .Secondary}}
      <td class="secondary" style="padding-left:20px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;">
        <a href="{{.Secondary.Link}}" target="_blank" style="color:#4b5563;text-decoration:none;border-bottom:1px solid #d1d5db;">{{.Secondary.Text}}</a>
      </td>
      {{- end}}
    </tr></table>
  </td></tr>
  {{- end}}
  {{- if .Notes}}
  <tr><td style="padding-top:22px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:13.5px;line-height:1.6;color:#6b7280;">
    {{- range .Notes}}<p style="margin:0 0 6px;">{{.}}</p>{{end}}
  </td></tr>
  {{- end}}
  {{- if .Help}}
  <tr><td style="padding-top:{{if .Notes}}6{{else}}22{{end}}px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:13.5px;line-height:1.6;">
    <a href="{{.Help.Link}}" target="_blank" style="color:#4b5563;text-decoration:underline;">{{.Help.Text}}</a>
  </td></tr>
  {{- end}}
  <tr><td style="padding-top:28px;">
    <div style="border-top:1px solid #ececef;padding-top:14px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:12px;line-height:1.7;color:#9ca3af;">
      {{- if .Action}}<div>{{.ButtonHelp}} <a href="{{.Action.Link}}" style="color:#6b7280;word-break:break-all;">{{.Action.Link}}</a></div>{{end}}
      {{- if .FooterNote}}<div>{{.FooterNote}}</div>{{end}}
      {{- if or .LegalText .ContactPreferences.Link}}<div>{{.LegalText}}{{if and .LegalText .ContactPreferences.Link}} · {{end}}{{if .ContactPreferences.Link}}<a href="{{.ContactPreferences.Link}}" style="color:#6b7280;">{{.ContactPreferences.Text}}</a>{{end}}</div>{{end}}
    </div>
  </td></tr>
</table>
</td></tr>
</table>
</body>
{{- end }}
</html>
