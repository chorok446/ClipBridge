package kr.clipbridge;

import android.app.Activity;
import android.content.*;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.concurrent.*;
import javax.net.ssl.SSLHandshakeException;
import org.json.JSONObject;

final class Transfer {
    private static final ExecutorService IO=Executors.newSingleThreadExecutor();
    static SharedPreferences settings(Context c){return c.getSharedPreferences("peer",Context.MODE_PRIVATE);}
    static String host(Context c){return settings(c).getString("host","");}
    interface Callback { void done(boolean ok,String message); }

    static void run(Activity a,String op,String ip,String code,String shared,Callback cb){
        boolean pairing="pair".equals(op);
        SharedPreferences pref=settings(a);
        String address=pairing?ip.trim():host(a);
        String key=code.replace("-","").replace(" ","").trim().toUpperCase(Locale.ROOT);
        if(address.isEmpty()){cb.done(false,"먼저 ClipBridge 앱에서 허브에 연결하세요.");return;}
        if(pairing && !key.matches("[A-Z2-7]{16}[0-9]{6}")){
            cb.done(false,"허브에 표시된 연결 코드 22자를 입력하세요.");return;
        }
        ClipboardManager board=a.getSystemService(ClipboardManager.class);
        String text=shared;
        if(op.equals("put")){
            if(text==null){
                if(!a.hasWindowFocus()){cb.done(false,"화면 잠금을 해제한 뒤 다시 시도하세요.");return;}
                ClipData clip=board.getPrimaryClip();
                if(ClipText.blocked(clip)){
                    cb.done(false,"민감한 항목과 방금 받은 항목은 공유하지 않습니다.");return;
                }
                text=ClipText.plain(clip);
            }
            if(text==null || text.isEmpty() || text.contains("\0") || text.getBytes(StandardCharsets.UTF_8).length>65536){
                cb.done(false,"64 KiB 이하의 텍스트를 먼저 복사하세요.");return;
            }
        }
        final String payload=text;
        final String pin=pairing?key.substring(0,16):pref.getString("pin","");
        final String token=pref.getString("token","");
        IO.execute(()->{
            try{
                JSONObject req=new JSONObject().put("op",op);
                if(pairing)req.put("code",key.substring(16));else req.put("token",token);
                if(op.equals("put"))req.put("text",payload);
                Wire.Result r=Wire.exchange(address,48321,pin,pairing,req.toString());
                JSONObject reply=new JSONObject(r.response);
                if(reply.has("error")){
                    String msg=reply.getString("error");
                    a.runOnUiThread(()->cb.done(false,msg));return;
                }
                if(pairing){
                    String auth=reply.getString("token");
                    if(auth.length()!=52 || !pref.edit().putString("host",address).putString("pin",r.pin).putString("token",auth).commit())throw new java.io.IOException();
                }
                String result=op.equals("get")?reply.getString("text"):"";
                a.runOnUiThread(()->{
                    if(a.isFinishing() || a.isDestroyed())return;
                    if(op.equals("get")){
                        if(!a.hasWindowFocus()){cb.done(false,"다시 받기를 눌러 주세요.");return;}
                        ClipText.write(board,result);
                    }
                    cb.done(true,pairing?"허브에 연결했습니다.":op.equals("get")?"복사 완료 · 붙여넣으세요.":"공유 완료 · 2분간 받을 수 있어요.");
                });
            }catch(Exception e){
                String message=e instanceof SSLHandshakeException?"허브 인증 실패 · IP와 코드를 확인하세요.":"연결 실패 · 허브 IP, Wi-Fi 또는 VPN을 확인하세요.";
                a.runOnUiThread(()->cb.done(false,message));
            }
        });
    }
}
