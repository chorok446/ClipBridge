package kr.clipbridge;

import java.util.regex.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import javax.net.ssl.SSLHandshakeException;

class WireProbe {
    public static void main(String[] args) throws Exception {
        String code=new BufferedReader(new InputStreamReader(System.in,StandardCharsets.UTF_8)).readLine().replace("-","");
        int port=Integer.parseInt(args[0]);
        String req="{\"op\":\"pair\",\"code\":\""+code.substring(16)+"\"}";
        try{
            Wire.exchange("127.0.0.1",port,"0000000000000000",true,req);
            throw new AssertionError("did not reject pin");
        }catch(SSLHandshakeException expected){}
        Wire.Result join=Wire.exchange("127.0.0.1",port,code.substring(0,16),true,req);
        Matcher m=Pattern.compile("[A-Z2-7]{52}").matcher(join.response);
        if(!m.find())throw new AssertionError("no token");
        String cred="\"token\":\""+m.group()+"\"";
        String r=Wire.exchange("127.0.0.1",port,join.pin,false,"{\"op\":\"get\","+cred+"}").response;
        if(!r.contains("Mac에서 갤럭시 🌊"))throw new AssertionError("get");
        String data="{\"op\":\"put\","+cred+",\"text\":\"S25에서 Windows ✨ https://example.org\"}";
        Wire.exchange("127.0.0.1",port,join.pin,false,data);
    }
}
