package kr.clipbridge;

import android.app.Activity;
import android.content.*;
import android.net.Uri;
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
        run(a,op,ip,code,shared,null,cb);
    }

    static JSONObject upload(String host,String pin,String token,Wire.Calls calls,byte[] image) throws Exception {
        String req=new JSONObject().put("op","putImage").put("token",token).put("size",image.length).toString();
        return new JSONObject(Wire.exchange(host,48321,pin,false,req,false,calls,image).response);
    }

    static void run(Activity a,String op,String ip,String code,String shared,Uri photo,Callback cb){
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
            if(text==null && photo==null){
                if(!a.hasWindowFocus()){cb.done(false,"화면 잠금을 해제한 뒤 다시 시도하세요.");return;}
                ClipData clip=board.getPrimaryClip();
                if(ClipText.blocked(clip)){
                    cb.done(false,"민감한 항목과 방금 받은 항목은 공유하지 않습니다.");return;
                }
                photo=ClipImage.fromClip(clip);
                text=ClipText.plain(clip);
            }
            if(photo==null && (text==null || text.isEmpty() || text.contains("\0") || text.getBytes(StandardCharsets.UTF_8).length>65536)){
                cb.done(false,"텍스트 또는 이미지 한 장을 먼저 복사하세요.");return;
            }
        }
        final Uri image=photo;
        final String payload=text;
        final String pin=pairing?key.substring(0,16):pref.getString("pin","");
        final String token=pref.getString("token","");
        IO.execute(()->{
            try{
                if (image!=null) {
                    byte[] data;
                    try { data=ClipImage.encode(a,image); }
                    catch(Exception | OutOfMemoryError unreadable){
                        a.runOnUiThread(()->cb.done(false,ClipImage.unavailable()));return;
                    }
                    if(!token.equals(pref.getString("token","")))return;
                    JSONObject res=upload(address,pin,token,new Wire.Calls(),data);
                    boolean ok=res.has("id");
                    a.runOnUiThread(()->cb.done(ok,ok?"이미지를 보냈습니다.":"전송 실패 · Mac 허브를 0.3 이상으로 업데이트하세요."));
                    return;
                }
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
